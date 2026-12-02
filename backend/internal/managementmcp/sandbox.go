package managementmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Sandbox limits. The JS engine has no I/O of its own: the only way out is the
// injected api object, which dispatches through the private management router.
// goja cannot cap heap usage, so the code size, call budget, wall-clock timeout
// and process-wide concurrency cap bound how much one execution can consume.
// execTimeout is a variable so tests can shorten it.
var execTimeout = 30 * time.Second

const (
	execMaxCodeBytes = 64 << 10
	execMaxCalls     = 50
	execMaxWrites    = 20
	execMaxLogBytes  = 64 << 10
	execMaxResult    = 512 << 10
	execMaxParallel  = 4
	execMaxCallStack = 512
)

var execSlots = make(chan struct{}, execMaxParallel)

type callRecord struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
}

type sandbox struct {
	ctx        context.Context
	vm         *goja.Runtime
	dispatcher http.Handler
	idx        *routeIndex
	identity   *authenticatedRequest
	calls      []callRecord
	writes     int
	logs       strings.Builder
	logsCut    bool
}

func runCode(ctx context.Context, dispatcher http.Handler, idx *routeIndex, code string) *mcp.CallToolResult {
	identity, _ := ctx.Value(requestKey{}).(*authenticatedRequest)
	if identity == nil || identity.principal == nil || identity.principal.UserID <= 0 {
		return toolError("MCP operation is not allowed")
	}
	if len(code) > execMaxCodeBytes {
		return toolError(fmt.Sprintf("code exceeds %d KiB", execMaxCodeBytes>>10))
	}
	select {
	case execSlots <- struct{}{}:
		defer func() { <-execSlots }()
	default:
		return toolError("The server is already running the maximum number of code executions; retry shortly")
	}
	// SDK transports may detach the handler context. Explicitly retain HTTP
	// disconnect cancellation and bound the whole execution.
	ctx, cancel := context.WithTimeout(ctx, execTimeout)
	defer cancel()
	stopOnDisconnect := context.AfterFunc(identity.request.Context(), cancel)
	defer stopOnDisconnect()
	if identity.request.Context().Err() != nil {
		return toolError("MCP request was cancelled")
	}

	s := &sandbox{ctx: ctx, vm: goja.New(), dispatcher: dispatcher, idx: idx, identity: identity}
	s.vm.SetMaxCallStackSize(execMaxCallStack)
	stopInterrupt := context.AfterFunc(ctx, func() {
		if ctx.Err() == context.DeadlineExceeded {
			s.vm.Interrupt(fmt.Sprintf("execution timed out after %s", execTimeout))
		} else {
			s.vm.Interrupt("execution was cancelled")
		}
	})
	defer stopInterrupt()
	s.install()

	value, err := s.vm.RunScript("agent.js", "(async () => {\n"+code+"\n})()")
	if err == nil {
		value, err = s.settle(value)
	}
	if err != nil {
		return s.finish(nil, describeJSError(err))
	}
	encoded, err := s.stringify(value)
	if err != nil {
		return s.finish(nil, "Cannot serialize the returned value: "+err.Error())
	}
	if len(encoded) > execMaxResult {
		return s.finish(nil, fmt.Sprintf("Returned value is %d KiB, above the %d KiB limit; filter or aggregate it in code before returning", len(encoded)>>10, execMaxResult>>10))
	}
	return s.finish(json.RawMessage(encoded), "")
}

// scriptStack drops the Go frames of native api.* functions from a JS stack.
func scriptStack(stack string) string {
	lines := strings.Split(strings.TrimRight(stack, "\n"), "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !strings.HasSuffix(line, "(native)") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// settle unwraps the async wrapper's promise. Every api call is synchronous, so
// the promise is settled once the script returns unless the code awaits
// something that never resolves.
func (s *sandbox) settle(value goja.Value) (goja.Value, error) {
	promise, ok := value.Export().(*goja.Promise)
	if !ok {
		return value, nil
	}
	switch promise.State() {
	case goja.PromiseStateFulfilled:
		return promise.Result(), nil
	case goja.PromiseStateRejected:
		reason := promise.Result()
		if obj, ok := reason.(*goja.Object); ok {
			if stack := obj.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
				return nil, fmt.Errorf("%s", scriptStack(stack.String()))
			}
		}
		return nil, fmt.Errorf("%s", reason.String())
	default:
		return nil, fmt.Errorf("the code awaited a promise that never settled (timers and network are unavailable)")
	}
}

func (s *sandbox) stringify(value goja.Value) ([]byte, error) {
	if value == nil || goja.IsUndefined(value) {
		return []byte("null"), nil
	}
	stringify, ok := goja.AssertFunction(s.vm.Get("JSON").ToObject(s.vm).Get("stringify"))
	if !ok {
		return nil, fmt.Errorf("JSON.stringify unavailable")
	}
	out, err := stringify(goja.Undefined(), value)
	if err != nil {
		return nil, err
	}
	if goja.IsUndefined(out) {
		return []byte("null"), nil
	}
	return []byte(out.String()), nil
}

func (s *sandbox) finish(result json.RawMessage, failure string) *mcp.CallToolResult {
	payload := map[string]any{"calls": s.calls}
	if s.calls == nil {
		payload["calls"] = []callRecord{}
	}
	if s.logs.Len() > 0 {
		logs := s.logs.String()
		if s.logsCut {
			logs += "\n…(console output truncated)"
		}
		payload["logs"] = logs
	}
	if failure != "" {
		payload["error"] = failure
	} else {
		payload["result"] = result
	}
	res := jsonResult(payload)
	res.IsError = res.IsError || failure != ""
	return res
}

func describeJSError(err error) string {
	switch e := err.(type) {
	case *goja.InterruptedError:
		return fmt.Sprint(e.Value())
	case *goja.Exception:
		return e.String()
	default:
		return err.Error()
	}
}

func (s *sandbox) install() {
	vm := s.vm
	console := vm.NewObject()
	for _, name := range []string{"log", "info", "warn", "error", "debug"} {
		prefix := ""
		if name == "warn" || name == "error" {
			prefix = strings.ToUpper(name) + ": "
		}
		_ = console.Set(name, func(call goja.FunctionCall) goja.Value {
			parts := make([]string, len(call.Arguments))
			for i, arg := range call.Arguments {
				parts[i] = s.format(arg)
			}
			s.log(prefix + strings.Join(parts, " "))
			return goja.Undefined()
		})
	}
	_ = vm.Set("console", console)

	api := vm.NewObject()
	// api.get(path, query?) and api.delete(path, {query, body}?) read query
	// parameters directly; writes take (path, body?, {query, idempotencyKey}?).
	_ = api.Set("get", func(call goja.FunctionCall) goja.Value {
		return s.call("GET", call.Argument(0), call.Argument(1), nil, goja.Undefined())
	})
	for _, method := range []string{"POST", "PUT", "PATCH"} {
		method := method
		_ = api.Set(strings.ToLower(method), func(call goja.FunctionCall) goja.Value {
			return s.call(method, call.Argument(0), optionField(call.Argument(2), "query"), call.Argument(1), call.Argument(2))
		})
	}
	del := func(call goja.FunctionCall) goja.Value {
		opts := call.Argument(1)
		return s.call("DELETE", call.Argument(0), optionField(opts, "query"), optionField(opts, "body"), opts)
	}
	_ = api.Set("delete", del)
	_ = api.Set("del", del)
	_ = api.Set("request", func(call goja.FunctionCall) goja.Value {
		opts := call.Argument(2)
		return s.call(strings.ToUpper(call.Argument(0).String()), call.Argument(1), optionField(opts, "query"), optionField(opts, "body"), opts)
	})
	_ = vm.Set("api", api)
	// Make the environment's limits discoverable from code.
	_ = vm.Set("limits", map[string]any{"timeout_seconds": int(execTimeout / time.Second), "max_calls": execMaxCalls, "max_writes": execMaxWrites})
}

func optionField(opts goja.Value, name string) goja.Value {
	if opts == nil || goja.IsUndefined(opts) || goja.IsNull(opts) {
		return nil
	}
	if obj, ok := opts.(*goja.Object); ok {
		return obj.Get(name)
	}
	return nil
}

func present(v goja.Value) bool { return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) }

func (s *sandbox) throw(message string, status int, body any) {
	errObj, _ := s.vm.New(s.vm.Get("Error"), s.vm.ToValue(message))
	if errObj != nil {
		_ = errObj.Set("status", status)
		if body != nil {
			_ = errObj.Set("body", s.vm.ToValue(body))
		}
		panic(errObj)
	}
	panic(s.vm.NewGoError(fmt.Errorf("%s", message)))
}

func (s *sandbox) call(method string, pathValue, queryValue, bodyValue, opts goja.Value) goja.Value {
	if !present(pathValue) {
		s.throw("api call requires a path such as \"/admin/accounts\"", 0, nil)
	}
	rawPath := pathValue.String()
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		s.throw("unsupported HTTP method "+method, 0, nil)
	}
	path, ok := normalizeGenericPath(rawPath)
	if !ok {
		s.throw("invalid path "+strconv.Quote(rawPath)+": use a plain path relative to /api/v1 such as /admin/accounts/12, with query parameters passed separately", 0, nil)
	}
	route, ok := s.idx.match(method, path)
	if !ok {
		s.throw("no "+method+" route matches "+strings.TrimPrefix(path, apiPrefix)+"; use search_api to find endpoints", 404, nil)
	}
	spec := genericSpec(route)
	if !toolAllowed(s.identity.principal, spec) {
		reason := "this MCP grant does not allow " + method + " " + strings.TrimPrefix(route.Path, apiPrefix)
		if s.identity.principal.ReadOnly && !spec.ReadOnly {
			reason += " (the grant is read-only)"
		}
		s.throw(reason, 403, nil)
	}
	if len(s.calls) >= execMaxCalls {
		s.throw(fmt.Sprintf("call budget exhausted: at most %d API calls per execution", execMaxCalls), 429, nil)
	}
	if method != "GET" {
		if s.writes >= execMaxWrites {
			s.throw(fmt.Sprintf("write budget exhausted: at most %d write calls per execution; split the work across executions", execMaxWrites), 429, nil)
		}
		s.writes++
	}
	query := url.Values{}
	if present(queryValue) {
		obj, ok := queryValue.(*goja.Object)
		if !ok {
			s.throw("query must be an object of parameter names to values", 0, nil)
		}
		for _, key := range obj.Keys() {
			v := obj.Get(key)
			if !present(v) {
				continue
			}
			if arr, ok := v.Export().([]any); ok {
				for _, item := range arr {
					query.Add(key, fmt.Sprint(item))
				}
				continue
			}
			query.Set(key, s.scalar(v))
		}
	}
	var body any
	hasBody := present(bodyValue)
	if hasBody {
		body = bodyValue.Export()
	}
	idempotencyKey := ""
	if key := optionField(opts, "idempotencyKey"); present(key) {
		idempotencyKey = key.String()
	}
	status, result, failure := callAPI(s.ctx, s.dispatcher, s.identity, spec, path, query, body, hasBody, idempotencyKey)
	s.calls = append(s.calls, callRecord{Method: method, Path: strings.TrimPrefix(path, apiPrefix), Status: status})
	if failure != "" {
		s.throw(failure, status, nil)
	}
	if status < 200 || status >= 300 {
		message := fmt.Sprintf("HTTP %d from %s %s", status, method, strings.TrimPrefix(path, apiPrefix))
		if m, ok := result.(map[string]any); ok {
			if text, ok := m["message"].(string); ok && text != "" {
				message += ": " + text
			}
			for _, field := range []string{"code", "reason"} {
				if text, ok := m[field].(string); ok && text != "" {
					message += " [" + text + "]"
					break
				}
			}
		}
		s.throw(message, status, result)
	}
	return s.vm.ToValue(unwrapEnvelope(result))
}

// unwrapEnvelope returns the data of the standard {code, message, data} response.
func unwrapEnvelope(result any) any {
	m, ok := result.(map[string]any)
	if !ok {
		return result
	}
	_, hasCode := m["code"]
	_, hasMessage := m["message"]
	if hasCode && hasMessage {
		return m["data"]
	}
	return result
}

func (s *sandbox) scalar(v goja.Value) string {
	switch x := v.Export().(type) {
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return v.String()
	}
}

func (s *sandbox) format(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	if _, isObj := v.(*goja.Object); !isObj {
		return v.String()
	}
	if encoded, err := s.stringify(v); err == nil {
		return string(encoded)
	}
	return v.String()
}

func (s *sandbox) log(line string) {
	if s.logsCut {
		return
	}
	if s.logs.Len()+len(line)+1 > execMaxLogBytes {
		s.logsCut = true
		return
	}
	s.logs.WriteString(line)
	s.logs.WriteByte('\n')
}
