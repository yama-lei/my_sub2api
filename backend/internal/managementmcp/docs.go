package managementmcp

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
)

// apidocs.json is generated from the web console's typed API client:
//
//go:generate node apidocs/generate.mjs
//go:embed apidocs/apidocs.json
var apiDocsJSON []byte

type docUsage struct {
	Function  string `json:"function,omitempty"`
	File      string `json:"file,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Signature string `json:"signature,omitempty"`
	Query     string `json:"query,omitempty"`
	Body      string `json:"body,omitempty"`
	Options   string `json:"options,omitempty"`
}

type apiDoc struct {
	Method string     `json:"method"`
	Path   string     `json:"path"`
	Usages []docUsage `json:"usages"`
	Types  []string   `json:"types"`
}

type apiDocFile struct {
	Endpoints []apiDoc          `json:"endpoints"`
	Types     map[string]string `json:"types"`
}

// coreModules are the areas an operations agent uses day to day. They rank
// first in search and are listed first in the module overview; everything else
// stays reachable but is marked "advanced".
var coreModules = []string{
	"/admin/accounts", "/admin/channels", "/admin/channel-monitors", "/admin/channel-monitor-v2",
	"/admin/channel-monitor-templates", "/admin/groups", "/admin/users", "/admin/subscriptions",
	"/admin/usage", "/admin/dashboard", "/admin/ops", "/admin/redeem-codes", "/admin/proxies",
	"/keys", "/usage", "/subscriptions", "/groups", "/channels", "/user/profile",
	"/user/platform-quotas", "/redeem", "/announcements",
}

// searchSynonyms lets operators search in Chinese against English route docs.
var searchSynonyms = map[string][]string{
	"渠道": {"channel"}, "账号": {"account"}, "帐号": {"account"}, "上游": {"account", "upstream"},
	"分组": {"group"}, "用户": {"user"}, "订阅": {"subscription"}, "用量": {"usage"}, "统计": {"stats"},
	"兑换码": {"redeem"}, "兑换": {"redeem"}, "优惠码": {"promo"}, "代理": {"prox"}, "监控": {"monitor"},
	"余额": {"balance"}, "公告": {"announcement"}, "删除": {"delete"}, "创建": {"create"}, "新增": {"create"},
	"添加": {"create"}, "修改": {"update"}, "更新": {"update"}, "错误": {"error"}, "运维": {"ops"},
	"模型": {"model"}, "密钥": {"key"}, "看板": {"dashboard"}, "仪表盘": {"dashboard"}, "调度": {"schedul"},
	"测试": {"test"}, "批量": {"batch"}, "设置": {"setting"}, "日志": {"log"}, "定价": {"pricing"}, "价格": {"pricing"},
}

type catalogEntry struct {
	route genericRoute
	rel   string // path template relative to /api/v1
	doc   *apiDoc
	core  bool
	text  string // lowercased search haystack
}

type apiCatalog struct {
	entries []*catalogEntry
	types   map[string]string
}

func newAPICatalog(idx *routeIndex) *apiCatalog {
	if idx == nil {
		return nil
	}
	var file apiDocFile
	if err := json.Unmarshal(apiDocsJSON, &file); err != nil {
		panic("managementmcp: invalid embedded apidocs.json: " + err.Error())
	}
	docs := map[string]*apiDoc{}
	for i := range file.Endpoints {
		d := &file.Endpoints[i]
		docs[d.Method+" "+normalizeTemplate(apiPrefix+d.Path)] = d
	}
	c := &apiCatalog{types: file.Types}
	for _, r := range idx.routes {
		e := &catalogEntry{route: r, rel: strings.TrimPrefix(r.Path, apiPrefix), doc: docs[r.Method+" "+normalizeTemplate(r.Path)]}
		e.core = moduleIsCore(e.rel)
		parts := []string{e.rel, r.Handler, r.Method}
		if e.doc != nil {
			for _, u := range e.doc.Usages {
				parts = append(parts, u.Function, u.Summary)
			}
		}
		e.text = strings.ToLower(strings.Join(parts, " "))
		c.entries = append(c.entries, e)
	}
	return c
}

func moduleIsCore(rel string) bool {
	for _, m := range coreModules {
		if rel == m || strings.HasPrefix(rel, m+"/") {
			return true
		}
	}
	return false
}

// moduleOf groups /admin/accounts/:id/x under /admin/accounts and /keys/:id under /keys.
func moduleOf(rel string) string {
	parts := strings.Split(strings.TrimPrefix(rel, "/"), "/")
	if len(parts) >= 2 && (parts[0] == "admin" || parts[0] == "user") && !strings.HasPrefix(parts[1], ":") {
		return "/" + parts[0] + "/" + parts[1]
	}
	return "/" + parts[0]
}

func (e *catalogEntry) summary() string {
	if e.doc != nil {
		for _, u := range e.doc.Usages {
			if u.Summary != "" {
				return u.Summary
			}
		}
		if len(e.doc.Usages) > 0 && e.doc.Usages[0].Function != "" {
			return e.doc.Usages[0].Function + " (" + e.route.Handler + ")"
		}
	}
	return e.route.Handler
}

func (e *catalogEntry) brief() map[string]any {
	out := map[string]any{"method": e.route.Method, "path": e.rel, "summary": e.summary()}
	if !e.core {
		out["advanced"] = true
	}
	return out
}

type allowFunc func(ToolSpec) bool

// modules returns an overview of API areas visible to the caller.
func (c *apiCatalog) modules(allowed allowFunc) []map[string]any {
	type agg struct {
		core       bool
		gets, rest int
	}
	byModule := map[string]*agg{}
	for _, e := range c.entries {
		if !allowed(genericSpec(e.route)) {
			continue
		}
		m := moduleOf(e.rel)
		a := byModule[m]
		if a == nil {
			a = &agg{core: moduleIsCore(m)}
			byModule[m] = a
		}
		if e.route.Method == "GET" {
			a.gets++
		} else {
			a.rest++
		}
	}
	names := make([]string, 0, len(byModule))
	for m := range byModule {
		names = append(names, m)
	}
	sort.Slice(names, func(i, j int) bool {
		if byModule[names[i]].core != byModule[names[j]].core {
			return byModule[names[i]].core
		}
		return names[i] < names[j]
	})
	out := make([]map[string]any, 0, len(names))
	for _, m := range names {
		a := byModule[m]
		item := map[string]any{"module": m, "read_endpoints": a.gets, "write_endpoints": a.rest}
		if !a.core {
			item["advanced"] = true
		}
		out = append(out, item)
	}
	return out
}

// search ranks endpoints by how many query terms they match, then by weight,
// with day-to-day (core) modules first on ties.
func (c *apiCatalog) search(query, module string, limit int, allowed allowFunc) []map[string]any {
	terms := searchTerms(query)
	type scored struct {
		e            *catalogEntry
		hits, weight int
	}
	var results []scored
	for _, e := range c.entries {
		if !allowed(genericSpec(e.route)) {
			continue
		}
		if module != "" && !(e.rel == module || strings.HasPrefix(e.rel, strings.TrimSuffix(module, "/")+"/")) {
			continue
		}
		s := scored{e: e}
		for _, group := range terms {
			matched := false
			for _, t := range group {
				if strings.Contains(e.text, t) {
					matched = true
					s.weight++
					if strings.Contains(strings.ToLower(e.rel), t) {
						s.weight += 2
					}
				}
			}
			if matched {
				s.hits++
			}
		}
		if len(terms) > 0 && s.hits == 0 {
			continue
		}
		if e.core {
			s.weight++
		}
		results = append(results, s)
	}
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.hits != b.hits {
			return a.hits > b.hits
		}
		if a.weight != b.weight {
			return a.weight > b.weight
		}
		return a.e.rel+a.e.route.Method < b.e.rel+b.e.route.Method
	})
	if len(results) > limit {
		results = results[:limit]
	}
	out := make([]map[string]any, 0, len(results))
	for _, s := range results {
		out = append(out, s.e.brief())
	}
	return out
}

// searchTerms returns one group per query word: the word itself plus any
// English synonyms, so "删除 渠道" matches "delete" and "channel".
func searchTerms(query string) [][]string {
	var groups [][]string
	for _, word := range strings.Fields(strings.ToLower(query)) {
		group := []string{word}
		for zh, en := range searchSynonyms {
			if strings.Contains(word, zh) {
				group = append(group, en...)
			}
		}
		// A method name also matches the HTTP verb in the haystack.
		switch word {
		case "list", "get", "查看", "查询", "列出":
			group = append(group, "get")
		case "remove", "删除":
			group = append(group, "delete")
		}
		groups = append(groups, group)
	}
	return groups
}

func (c *apiCatalog) lookup(idx *routeIndex, method, path string) (*catalogEntry, bool) {
	full, ok := normalizeGenericPath(path)
	if !ok {
		return nil, false
	}
	route, ok := idx.find(method, full)
	if !ok {
		route, ok = idx.match(method, full)
	}
	if !ok {
		return nil, false
	}
	for _, e := range c.entries {
		if e.route.Method == route.Method && e.route.Path == route.Path {
			return e, true
		}
	}
	return nil, false
}

func (c *apiCatalog) describe(e *catalogEntry) map[string]any {
	out := map[string]any{
		"method": e.route.Method, "path": e.rel, "backend_handler": e.route.Handler,
		"call": "api." + strings.ToLower(e.route.Method) + "(\"" + e.rel + "\", ...)",
	}
	if !e.core {
		out["advanced"] = true
	}
	if e.doc == nil {
		out["note"] = "No console documentation for this route. GET a related resource to learn field names, or read the 400 error message."
		return out
	}
	out["console_usages"] = e.doc.Usages
	if len(e.doc.Types) > 0 {
		types := map[string]string{}
		for _, name := range e.doc.Types {
			if text, ok := c.types[name]; ok {
				types[name] = text
			}
		}
		out["typescript_types"] = types
	}
	out["note"] = "console_usages show how the web console calls this route (TypeScript). Query parameters are in `params`; the second argument of post/put/patch is the JSON body. api.* returns the response's `data` field."
	return out
}

// DocumentedEndpoints lists "METHOD /api/v1/path" for every endpoint in the
// embedded API docs, so route tests can detect stale documentation.
func DocumentedEndpoints() []string {
	var file apiDocFile
	if err := json.Unmarshal(apiDocsJSON, &file); err != nil {
		return nil
	}
	out := make([]string, 0, len(file.Endpoints))
	for _, e := range file.Endpoints {
		out = append(out, e.Method+" "+apiPrefix+e.Path)
	}
	return out
}
