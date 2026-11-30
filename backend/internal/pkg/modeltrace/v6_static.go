package modeltrace

// Static lookup tables and numeric helpers of the ModelTrace v6 engine.
// Line-by-line port of static/fingerprint-core.js (sections 2-3).

import (
	"math"
	"sort"
	"strconv"
)

const (
	gammaCondVMF   = 0.38
	uUniformWeight = 0.20
	uSiblingWeight = 0.80
	alphaSibling   = 0.65
	siblingClip    = 6.0
)

var (
	vmfWeights6 = [6]float64{0.22, 0.15, 0.15, 0.15, 0.16, 0.17}
	resScales   = [3]float64{16.0, 64.0, 1e10}
	lagBinsEdge = []int{1, 2, 4, 8, 16, 32, 64, 128, 256, 400}
)

func rangeCols(spans ...[2]int) []int {
	var cols []int
	for _, s := range spans {
		for i := s[0]; i < s[1]; i++ {
			cols = append(cols, i)
		}
	}
	return cols
}

var (
	stableCdfCols  = rangeCols([2]int{0, 64}, [2]int{86, 154}, [2]int{195, 225})
	subliminalCols = rangeCols([2]int{0, 12}, [2]int{22, 44}, [2]int{54, 64}, [2]int{86, 96}, [2]int{96, 104},
		[2]int{113, 125}, [2]int{125, 133}, [2]int{142, 154}, [2]int{195, 225})
	macroCols = func() []int {
		sub := map[int]bool{}
		for _, c := range subliminalCols {
			sub[c] = true
		}
		var cols []int
		for c := 0; c < 225; c++ {
			if !sub[c] {
				cols = append(cols, c)
			}
		}
		return cols
	}()
)

func legPolyMatrix(x []float64, maxDeg int) []float64 {
	n := len(x)
	out := make([]float64, n*maxDeg)
	pKm1 := make([]float64, n)
	pK := make([]float64, n)
	for i := 0; i < n; i++ {
		pKm1[i] = 1.0
		pK[i] = x[i]
		if maxDeg >= 1 {
			out[i*maxDeg] = x[i]
		}
	}
	for k := 1; k < maxDeg; k++ {
		c1 := 2.0*float64(k) + 1.0
		invKp1 := 1.0 / (float64(k) + 1.0)
		for i := 0; i < n; i++ {
			pKp1 := (c1*x[i]*pK[i] - float64(k)*pKm1[i]) * invKp1
			out[i*maxDeg+k] = pKp1
			pKm1[i] = pK[i]
			pK[i] = pKp1
		}
	}
	return out
}

func makeLexPerms(m int) [][]int {
	var res [][]int
	used := make([]bool, m)
	var cur []int
	var dfs func()
	dfs = func() {
		if len(cur) == m {
			res = append(res, append([]int(nil), cur...))
			return
		}
		for i := 0; i < m; i++ {
			if !used[i] {
				used[i] = true
				cur = append(cur, i)
				dfs()
				cur = cur[:len(cur)-1]
				used[i] = false
			}
		}
	}
	dfs()
	return res
}

type staticTables struct {
	resBasis     []float64 // 355 x 32
	margBasis    []float64 // 355 x 29
	cdfPerms     [3][]int32
	invCdfPerms  [3][]int32
	jumpOrder    []int16 // 355 x 355
	invJumpOrder []int16
	markovB      []float64 // 355 x 355 x 11
	distMat      []float64
	distSqMat    []float64
	lagLut       [52]int8
	hCum         []float64
	perms3       [][]int
	perms4       [][]int
	isPrime      []float64
	hund         []int32
	ten          []int32
	unit         []int32
	dlen         []int32
	dsum         []int32
	isRepdigit   []float64
	isPalin      []float64
	isAsc        []float64
	isDesc       []float64
	stepLut      []int32 // 709
	proxLo       [5][]int32
	proxHi       [5][]int32
}

func sortedIndex(n int, key func(i int) int) []int32 {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return key(idx[a]) < key(idx[b]) })
	out := make([]int32, n)
	for i, v := range idx {
		out[i] = int32(v)
	}
	return out
}

// stat is built lazily together with the bank (see getBank).

func buildStaticTables() *staticTables {
	s := &staticTables{}
	coord := make([]float64, 355)
	xGrid := make([]float64, 355)
	hundGrid := make([]float64, 355)
	for i := 0; i < 355; i++ {
		v := float64(i + 1)
		coord[i] = 2.0*(v-0.5)/355.0 - 1.0
		xGrid[i] = 2.0*(v-1.0)/354.0 - 1.0
		hundGrid[i] = 2.0*math.Floor(v/100)/3.0 - 1.0
	}

	leg12 := legPolyMatrix(coord, 12)
	s.resBasis = make([]float64, 355*32)
	for i := 0; i < 355; i++ {
		v := i + 1
		off := i * 32
		for k := 0; k < 12; k++ {
			s.resBasis[off+k] = leg12[i*12+k]
		}
		s.resBasis[off+12+v%10] = 1.0
		s.resBasis[off+22+(v/10)%10] = 1.0
	}

	leg8 := legPolyMatrix(xGrid, 8)
	legH3 := legPolyMatrix(hundGrid, 3)
	s.margBasis = make([]float64, 355*29)
	for i := 0; i < 355; i++ {
		v := i + 1
		u := float64(v % 10)
		t := float64((v / 10) % 10)
		off := i * 29
		p := 0
		push := func(x float64) { s.margBasis[off+p] = x; p++ }
		for k := 0; k < 8; k++ {
			push(leg8[i*8+k])
		}
		for k := 1; k <= 5; k++ {
			push(math.Cos(2.0 * math.Pi * float64(k) * u / 10.0))
		}
		for k := 1; k <= 4; k++ {
			push(math.Sin(2.0 * math.Pi * float64(k) * u / 10.0))
		}
		for k := 1; k <= 5; k++ {
			push(math.Cos(2.0 * math.Pi * float64(k) * t / 10.0))
		}
		for k := 1; k <= 4; k++ {
			push(math.Sin(2.0 * math.Pi * float64(k) * t / 10.0))
		}
		for k := 0; k < 3; k++ {
			push(legH3[i*3+k])
		}
	}

	s.cdfPerms[0] = sortedIndex(355, func(a int) int { return a })
	s.cdfPerms[1] = sortedIndex(355, func(a int) int { return ((a+1)%10)*1000 + a })
	s.cdfPerms[2] = sortedIndex(355, func(a int) int { return (((a+1)/10)%10)*1000 + a })
	for p := 0; p < 3; p++ {
		inv := make([]int32, 355)
		for i := 0; i < 355; i++ {
			inv[s.cdfPerms[p][i]] = int32(i)
		}
		s.invCdfPerms[p] = inv
	}

	s.jumpOrder = make([]int16, 355*355)
	s.invJumpOrder = make([]int16, 355*355)
	for pv := 0; pv < 355; pv++ {
		jo := sortedIndex(355, func(a int) int { return absInt(a-pv)*1000 + a })
		rowOff := pv * 355
		for j := 0; j < 355; j++ {
			s.jumpOrder[rowOff+j] = int16(jo[j])
			s.invJumpOrder[rowOff+int(jo[j])] = int16(j)
		}
	}

	s.markovB = make([]float64, 355*355*11)
	s.distMat = make([]float64, 355*355)
	s.distSqMat = make([]float64, 355*355)
	b2f := func(b bool) float64 {
		if b {
			return 1.0
		}
		return 0.0
	}
	for u := 0; u < 355; u++ {
		for v := 0; v < 355; v++ {
			d := absInt(v - u)
			dn := float64(d) / 355.0
			uv := u*355 + v
			s.distMat[uv] = dn
			s.distSqMat[uv] = dn * dn
			bo := uv * 11
			s.markovB[bo+0] = b2f(d == 0)
			s.markovB[bo+1] = b2f(d == 1)
			s.markovB[bo+2] = b2f(d == 2)
			s.markovB[bo+3] = b2f(d >= 3 && d <= 5)
			s.markovB[bo+4] = b2f(d >= 6 && d <= 12)
			s.markovB[bo+5] = b2f(d >= 13 && d <= 30)
			s.markovB[bo+6] = dn
			s.markovB[bo+7] = b2f(v > u)
			s.markovB[bo+8] = b2f(v%10 == u%10)
			s.markovB[bo+9] = b2f(v%10 == (u+1)%10)
			s.markovB[bo+10] = b2f(v/100 == u/100)
		}
	}

	s.lagLut[2] = 1
	s.lagLut[3] = 2
	for i := 4; i < 7; i++ {
		s.lagLut[i] = 3
	}
	for i := 7; i < 13; i++ {
		s.lagLut[i] = 4
	}
	for i := 13; i < 25; i++ {
		s.lagLut[i] = 5
	}
	for i := 25; i < 51; i++ {
		s.lagLut[i] = 6
	}

	s.hCum = make([]float64, 355)
	hs := 0.0
	for i := 0; i < 355; i++ {
		hs += 1.0 / (355.0 - float64(i))
		s.hCum[i] = hs
	}

	s.isPrime = make([]float64, 355)
	for i := range s.isPrime {
		s.isPrime[i] = 1.0
	}
	s.isPrime[0] = 0.0
	for v := 2; v <= 355; v++ {
		rLim := int(math.Floor(math.Sqrt(float64(v))))
		for d := 2; d <= rLim; d++ {
			if v%d == 0 {
				s.isPrime[v-1] = 0.0
				break
			}
		}
	}

	s.hund = make([]int32, 355)
	s.ten = make([]int32, 355)
	s.unit = make([]int32, 355)
	s.dlen = make([]int32, 355)
	s.dsum = make([]int32, 355)
	s.isRepdigit = make([]float64, 355)
	s.isPalin = make([]float64, 355)
	s.isAsc = make([]float64, 355)
	s.isDesc = make([]float64, 355)
	for i := 0; i < 355; i++ {
		v := i + 1
		s.hund[i] = int32(v / 100)
		s.ten[i] = int32((v / 10) % 10)
		s.unit[i] = int32(v % 10)
		if v >= 10 {
			s.dlen[i]++
		}
		if v >= 100 {
			s.dlen[i]++
		}
		s.dsum[i] = s.hund[i] + s.ten[i] + s.unit[i]
		str := strconv.Itoa(v)
		if len(str) >= 2 {
			same := true
			pal, asc, desc := true, true, true
			for k := 0; k < len(str)-1; k++ {
				if str[k] != str[0] || str[k+1] != str[0] {
					same = false
				}
				if str[k] != str[len(str)-1-k] {
					pal = false
				}
				if !(str[k] < str[k+1]) {
					asc = false
				}
				if !(str[k] > str[k+1]) {
					desc = false
				}
			}
			if same {
				s.isRepdigit[i] = 1.0
			}
			if pal {
				s.isPalin[i] = 1.0
			}
			if asc {
				s.isAsc[i] = 1.0
			}
			if desc {
				s.isDesc[i] = 1.0
			}
		}
	}

	stepEdges := []int{-200, -135, -90, -60, -40, -26, -17, -11, -7, -4, -3, -2, -1, 0,
		1, 2, 3, 5, 8, 12, 18, 27, 41, 61, 91, 136, 201}
	s.stepLut = make([]int32, 709)
	for d := -354; d <= 354; d++ {
		b := 0
		for b < len(stepEdges) && stepEdges[b] <= d {
			b++
		}
		s.stepLut[d+354] = int32(b)
	}

	for r, rad := range []int{1, 2, 5, 12, 25} {
		lo := make([]int32, 355)
		hi := make([]int32, 355)
		for z := 0; z < 355; z++ {
			lo[z] = int32(max(z-rad, 0))
			hi[z] = int32(min(z+rad+1, 355))
		}
		s.proxLo[r] = lo
		s.proxHi[r] = hi
	}
	s.perms3 = makeLexPerms(3)
	s.perms4 = makeLexPerms(4)
	return s
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ---------------------------------------------------------------------------
// Basic math helpers
// ---------------------------------------------------------------------------

func meanArr(a []float64) float64 {
	if len(a) == 0 {
		return 0.0
	}
	s := 0.0
	for _, v := range a {
		s += v
	}
	return s / float64(len(a))
}

func stdArr(a []float64) float64 {
	if len(a) == 0 {
		return 0.0
	}
	m := meanArr(a)
	s := 0.0
	for _, v := range a {
		d := v - m
		s += d * d
	}
	return math.Sqrt(s / float64(len(a)))
}

func dotArr(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}

func normArr(a []float64) float64 { return math.Sqrt(dotArr(a, a)) }

func corrcoef1d(a, b []float64) float64 {
	n := len(a)
	if n < 2 {
		return 0.0
	}
	ma, mb := meanArr(a), meanArr(b)
	var sab, saa, sbb float64
	for i := 0; i < n; i++ {
		da := a[i] - ma
		db := b[i] - mb
		sab += da * db
		saa += da * da
		sbb += db * db
	}
	den := math.Sqrt(saa * sbb)
	if den > 1e-12 {
		return sab / den
	}
	return 0.0
}

func sortedCopy(vals []float64) []float64 {
	s := append([]float64(nil), vals...)
	sort.Float64s(s)
	return s
}

func quantileLinear(vals []float64, qs []float64) []float64 {
	sorted := sortedCopy(vals)
	n := len(sorted)
	out := make([]float64, len(qs))
	for i, q := range qs {
		idx := q * float64(n-1)
		lo := int(math.Floor(idx))
		hi := min(lo+1, n-1)
		out[i] = sorted[lo] + (idx-float64(lo))*(sorted[hi]-sorted[lo])
	}
	return out
}

func logsumexp1d(v []float64) float64 {
	m := math.Inf(-1)
	for _, x := range v {
		if x > m {
			m = x
		}
	}
	if math.IsInf(m, 0) || math.IsNaN(m) {
		return m
	}
	s := 0.0
	for _, x := range v {
		s += math.Exp(x - m)
	}
	return m + math.Log(s)
}

func logaddexp(a, b float64) float64 {
	if math.IsInf(a, -1) {
		return b
	}
	if math.IsInf(b, -1) {
		return a
	}
	mx := b
	if a > b {
		mx = a
	}
	return mx + math.Log(math.Exp(a-mx)+math.Exp(b-mx))
}

func logaddexp0(val float64) float64 {
	if val > 0.0 {
		return val + math.Log1p(math.Exp(-val))
	}
	return math.Log1p(math.Exp(val))
}

func medianSortedCopy(arr []float64) float64 {
	s := sortedCopy(arr)
	n := len(s)
	mid := n >> 1
	if n&1 == 1 {
		return s[mid]
	}
	return 0.5 * (s[mid-1] + s[mid])
}
