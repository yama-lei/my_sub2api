package modeltrace

// Portable v6 bank decoding. Port of decodePortableBank and the base64 tensor
// unpackers in static/fingerprint-core.js.

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// packedF64 is a base64 float64 (little-endian) string or {"f32": base64}.
type packedF64 []float64

func (p *packedF64) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*p = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		raw, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return err
		}
		out := make([]float64, len(raw)/8)
		for i := range out {
			out[i] = math.Float64frombits(binary.LittleEndian.Uint64(raw[i*8:]))
		}
		*p = out
		return nil
	}
	var obj struct {
		F32 string `json:"f32"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(obj.F32)
	if err != nil {
		return err
	}
	out := make([]float64, len(raw)/4)
	for i := range out {
		out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:])))
	}
	*p = out
	return nil
}

// packedI32 is a base64 little-endian int32 array.
type packedI32 []int32

func (p *packedI32) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	out := make([]int32, len(raw)/4)
	for i := range out {
		out[i] = int32(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	*p = out
	return nil
}

// quantMat is a row-scaled int16/int8 quantized matrix, decoded to float64.
type quantMat struct {
	rows, cols int
	data       []float64
}

func (m *quantMat) UnmarshalJSON(data []byte) error {
	var obj struct {
		Shape  []int  `json:"shape"`
		Bits   int    `json:"bits"`
		Scales string `json:"scales"`
		Data   string `json:"data"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	if len(obj.Shape) != 2 {
		return fmt.Errorf("modeltrace: bad matrix shape %v", obj.Shape)
	}
	m.rows, m.cols = obj.Shape[0], obj.Shape[1]
	m.data = make([]float64, m.rows*m.cols)
	if m.rows == 0 || m.cols == 0 {
		return nil
	}
	sBytes, err := base64.StdEncoding.DecodeString(obj.Scales)
	if err != nil {
		return err
	}
	qBytes, err := base64.StdEncoding.DecodeString(obj.Data)
	if err != nil {
		return err
	}
	isI8 := obj.Bits == 8
	need := m.rows * m.cols * 2
	if isI8 {
		need = m.rows * m.cols
	}
	if len(sBytes) < m.rows*4 || len(qBytes) < need {
		return fmt.Errorf("modeltrace: truncated matrix %dx%d", m.rows, m.cols)
	}
	for r := 0; r < m.rows; r++ {
		sc := float64(math.Float32frombits(binary.LittleEndian.Uint32(sBytes[r*4:])))
		off := r * m.cols
		for c := 0; c < m.cols; c++ {
			var q float64
			if isI8 {
				q = float64(int8(qBytes[off+c]))
			} else {
				q = float64(int16(binary.LittleEndian.Uint16(qBytes[(off+c)*2:])))
			}
			m.data[off+c] = q * sc
		}
	}
	return nil
}

func (m *quantMat) mulVec(vec []float64) []float64 {
	out := make([]float64, m.rows)
	for r := 0; r < m.rows; r++ {
		row := m.data[r*m.cols : (r+1)*m.cols]
		s := 0.0
		for c, v := range row {
			s += v * vec[c]
		}
		out[r] = s
	}
	return out
}

type psiSpline struct {
	XMax float64   `json:"x_max"`
	Y    packedF64 `json:"y"`
	Dy   packedF64 `json:"dy"`
}

type pvPacket struct {
	Mu0   packedF64 `json:"mu0"`
	Sc    packedF64 `json:"sc"`
	UCot  packedF64 `json:"u_cot"`
	DampC float64   `json:"damp_c"`
	Q     *quantMat `json:"Q"`
	W1    *quantMat `json:"W1"`
	Q1    *quantMat `json:"Q1"`
	B1    packedF64 `json:"b1"`
	R1    float64   `json:"r1"`
	W3    *quantMat `json:"W3"`
	Q3    *quantMat `json:"Q3"`
	B3    packedF64 `json:"b3"`
	R3    float64   `json:"r3"`
}

type vmfOpenEst struct {
	Kap1 packedF64 `json:"kap1"`
	Ln1  packedF64 `json:"ln1"`
	Kap3 packedF64 `json:"kap3"`
	Ln3  packedF64 `json:"ln3"`
	Kh1  packedF64 `json:"kh1"`
	Lnh1 packedF64 `json:"lnh1"`
	Kh3  packedF64 `json:"kh3"`
	Lnh3 packedF64 `json:"lnh3"`
}

type vmfPacket struct {
	R         int        `json:"r"`
	Mu0       packedF64  `json:"mu0"`
	Sc        packedF64  `json:"sc"`
	PProj     *quantMat  `json:"P_proj"`
	OffsetSub packedF64  `json:"offset_sub"`
	MUnitBase packedF64  `json:"M_unit_base"`
	KappaC    packedF64  `json:"kappa_c"`
	RhoC      packedF64  `json:"rho_c"`
	RhoSib    packedF64  `json:"rho_sib"`
	EffN      packedF64  `json:"eff_n"`
	OpenEst   vmfOpenEst `json:"open_est"`
	spline    *psiSpline
}

type krrPacket struct {
	NLm      int       `json:"n_lm"`
	Bw       float64   `json:"bw"`
	Mu       packedF64 `json:"mu"`
	Sd       packedF64 `json:"sd"`
	PKrr     *quantMat `json:"P_krr"`
	ZLm      *quantMat `json:"Z_lm"`
	AlphaRbf packedF64 `json:"alpha_rbf"`
	AlphaLap packedF64 `json:"alpha_lap"`
	HRbf     *quantMat `json:"H_rbf"`
	HLap     *quantMat `json:"H_lap"`
}

type refEtPair struct {
	A    int       `json:"a"`
	B    int       `json:"b"`
	W1   packedF64 `json:"w1"`
	M1   packedF64 `json:"m1"`
	Wi   packedI32 `json:"wi"`
	Wv   packedF64 `json:"wv"`
	Emid float64   `json:"emid"`
	W2   packedF64 `json:"w2"`
	M2   packedF64 `json:"m2"`
	MuA  packedF64 `json:"mu_a"`
	MuB  packedF64 `json:"mu_b"`
	Var2 packedF64 `json:"var2"`
	Rel  float64   `json:"rel"`
	wMap map[int32]float64
}

type refEtPacket struct {
	MuC   packedF64   `json:"mu_c"`
	ScC   packedF64   `json:"sc_c"`
	MuG   packedF64   `json:"mu_g"`
	ScG   packedF64   `json:"sc_g"`
	Pairs []refEtPair `json:"pairs"`
}

type srefScaler struct {
	Mu  packedF64       `json:"mu"`
	Sc  packedF64       `json:"sc"`
	Uc  json.RawMessage `json:"uc"`
	Dmp json.RawMessage `json:"dmp"`
	Rc  *int            `json:"rc"`
	uc  []float64
	dmp []float64
	rc  int
}

type srefPair struct {
	A      int         `json:"a"`
	B      int         `json:"b"`
	Ws     []packedF64 `json:"ws"`
	Mids   []packedF64 `json:"mids"`
	Wi     packedI32   `json:"wi"`
	Wv     packedF64   `json:"wv"`
	EmidS  float64     `json:"emid_s"`
	Bias   float64     `json:"bias"`
	Rel    float64     `json:"rel"`
	VmfMid float64     `json:"vmf_mid"`
	wMap   map[int32]float64
}

type srefB4Packet struct {
	Scalers []srefScaler `json:"scalers"`
	Pairs   []srefPair   `json:"pairs"`
}

type portableBank struct {
	M              int                  `json:"M"`
	PresentSources []string             `json:"present_sources"`
	Hazard         packedF64            `json:"hazard"`
	ArB0           packedF64            `json:"ar_b0"`
	ArA0           packedF64            `json:"ar_a0"`
	RvCoefs        packedF64            `json:"rv_coefs"`
	RvShared       packedF64            `json:"rv_shared"`
	PsiSplines     map[string]psiSpline `json:"psi_splines"`
	Pvs            []pvPacket           `json:"pvs"`
	Vmfs           []vmfPacket          `json:"vmfs"`
	KrMm           krrPacket            `json:"kr_mm"`
	RefEt          refEtPacket          `json:"ref_et"`
	SrefB4         srefB4Packet         `json:"sref_b4"`
	Theta1         packedF64            `json:"theta_1"`
	Theta3         packedF64            `json:"theta_3"`
	Tau1           float64              `json:"tau_1"`
	Tau2           *float64             `json:"tau_2"`
	Tau3           float64              `json:"tau_3"`

	arMBase []float64
	tau2    float64
}

func makeWMap(wi []int32, wv []float64) map[int32]float64 {
	m := make(map[int32]float64, len(wi))
	for i, k := range wi {
		m[k] = wv[i]
	}
	return m
}

// finalize derives the cached tensors decodePortableBank computes in JS.
func (p *portableBank) finalize() error {
	if p.M != len(p.PresentSources) || p.M < 2 {
		return fmt.Errorf("modeltrace: v6 bank M=%d does not match %d sources", p.M, len(p.PresentSources))
	}
	if len(p.Pvs) != 5 || len(p.Vmfs) != 6 || len(p.ArA0) < 20 || len(p.ArB0) != dimension {
		return fmt.Errorf("modeltrace: v6 bank has unexpected layout (pvs=%d vmfs=%d)", len(p.Pvs), len(p.Vmfs))
	}
	p.arMBase = make([]float64, dimension*dimension)
	for u := 0; u < dimension; u++ {
		for v := 0; v < dimension; v++ {
			bo := (u*dimension + v) * 11
			s := p.ArB0[v]
			for k := 0; k < 11; k++ {
				s += stat.markovB[bo+k] * p.ArA0[k]
			}
			p.arMBase[u*dimension+v] = s
		}
	}
	for i := range p.Pvs {
		pv := &p.Pvs[i]
		if pv.Q != nil {
			pv.Q1, pv.Q3 = pv.Q, pv.Q
		}
		if pv.Q1 == nil || pv.Q3 == nil || pv.W1 == nil || pv.W3 == nil {
			return fmt.Errorf("modeltrace: v6 bank pv %d missing matrices", i)
		}
	}
	for i := range p.Vmfs {
		vm := &p.Vmfs[i]
		sp, ok := p.PsiSplines[strconv.Itoa(vm.R)]
		if !ok || vm.PProj == nil {
			return fmt.Errorf("modeltrace: v6 bank vmf %d missing spline r=%d", i, vm.R)
		}
		vm.spline = &sp
	}
	for i := range p.RefEt.Pairs {
		pm := &p.RefEt.Pairs[i]
		pm.wMap = makeWMap(pm.Wi, pm.Wv)
	}
	for i := range p.SrefB4.Scalers {
		s := &p.SrefB4.Scalers[i]
		if s.Rc != nil {
			s.rc = *s.Rc
			if s.rc > 0 {
				var uc, dmp packedF64
				if err := json.Unmarshal(s.Uc, &uc); err != nil {
					return fmt.Errorf("modeltrace: sref scaler %d uc: %w", i, err)
				}
				if err := json.Unmarshal(s.Dmp, &dmp); err != nil {
					return fmt.Errorf("modeltrace: sref scaler %d dmp: %w", i, err)
				}
				s.uc, s.dmp = uc, dmp
			}
		} else {
			var dmpVal float64
			if len(s.Dmp) > 0 {
				if err := json.Unmarshal(s.Dmp, &dmpVal); err != nil {
					return fmt.Errorf("modeltrace: sref scaler %d dmp: %w", i, err)
				}
			}
			if dmpVal > 0 {
				var uc packedF64
				if err := json.Unmarshal(s.Uc, &uc); err != nil {
					return fmt.Errorf("modeltrace: sref scaler %d uc: %w", i, err)
				}
				s.uc, s.dmp, s.rc = uc, []float64{dmpVal}, 1
			}
		}
	}
	for i := range p.SrefB4.Pairs {
		pm := &p.SrefB4.Pairs[i]
		pm.wMap = makeWMap(pm.Wi, pm.Wv)
	}
	if p.Tau2 != nil {
		p.tau2 = *p.Tau2
	} else {
		p.tau2 = 0.5 * (p.Tau1 + p.Tau3)
	}
	return nil
}
