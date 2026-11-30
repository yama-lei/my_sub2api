package modeltrace

// Geometry / Markov / chunk feature extractors of the ModelTrace v6 engine.
// Line-by-line port of static/fingerprint-core.js.

import (
	"math"
	"sort"
)

func splitChunks[T any](arr []T, k int) [][]T {
	n := len(arr)
	base := n / k
	rem := n % k
	out := make([][]T, 0, k)
	pos := 0
	for i := 0; i < k; i++ {
		sz := base
		if i < rem {
			sz++
		}
		out = append(out, arr[pos:pos+sz])
		pos += sz
	}
	return out
}

func signF(v float64) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	default:
		return 0
	}
}

// ordinalPattern returns the argsort of vals (stable, ties broken by index).
func ordinalPattern(vals []int32) []int {
	idx := make([]int, len(vals))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return vals[idx[a]] < vals[idx[b]] })
	return idx
}

func extractGeometryFast(arr []int32) []float64 {
	n := len(arr)
	nf := float64(n)
	u := make([]float64, n)
	x := make([]float64, n)
	cnt := make([]float64, dimension)
	for i := 0; i < n; i++ {
		u[i] = (float64(arr[i]) - 0.5) / 355.0
		x[i] = 2.0*u[i] - 1.0
		cnt[arr[i]-1]++
	}
	avgRank := make([]float64, dimension)
	cum := 0.0
	for z := 0; z < dimension; z++ {
		cum += cnt[z]
		avgRank[z] = cum - cnt[z] + 0.5*(cnt[z]+1.0)
	}
	r := make([]float64, n)
	rx := make([]float64, n)
	for i := 0; i < n; i++ {
		r[i] = (avgRank[arr[i]-1] - 0.5) / nf
		rx[i] = 2.0*r[i] - 1.0
	}

	feats := make([]float64, 0, 640)
	pLeg := legPolyMatrix(x, 16)
	for d := 0; d < 16; d++ {
		s := 0.0
		for i := 0; i < n; i++ {
			s += pLeg[i*16+d]
		}
		feats = append(feats, s/nf)
	}
	for _, k := range []float64{1, 2, 3, 4, 6, 8, 12, 16, 24, 32} {
		sc, ss := 0.0, 0.0
		f := 2.0 * math.Pi * k
		for i := 0; i < n; i++ {
			ang := f * u[i]
			sc += math.Cos(ang)
			ss += math.Sin(ang)
		}
		feats = append(feats, sc/nf, ss/nf)
	}

	qs := make([]float64, 19)
	for i := range qs {
		qs[i] = 0.05 * float64(i+1)
	}
	uq := quantileLinear(u, qs)
	for i := 0; i < 19; i++ {
		feats = append(feats, uq[i]-qs[i])
	}
	var cLt05, cGt95, cMid int
	for i := 0; i < n; i++ {
		if u[i] < 0.05 {
			cLt05++
		}
		if u[i] > 0.95 {
			cGt95++
		}
		if u[i] > 0.45 && u[i] < 0.55 {
			cMid++
		}
	}
	feats = append(feats,
		meanArr(u), stdArr(u), uq[14]-uq[4], uq[17]-uq[1],
		float64(cLt05)/nf, float64(cGt95)/nf, float64(cMid)/nf, math.Log(nf/200.0))

	arrF := int32sToF64(arr)
	meanAf := meanArr(arrF)
	stdAf := stdArr(arrF) + 1e-9
	meanR := meanArr(r)
	stdR := stdArr(r) + 1e-9
	z := make([]float64, n)
	rz := make([]float64, n)
	for i := 0; i < n; i++ {
		z[i] = (arrF[i] - meanAf) / stdAf
		rz[i] = (r[i] - meanR) / stdR
	}

	for _, lag := range []int{1, 2, 3, 4, 5, 6, 8, 10, 12, 16, 24, 32} {
		if n <= lag {
			feats = append(feats, make([]float64, 13)...)
			continue
		}
		m := n - lag
		var zz, rzz, lr, l2r, lr2, l2r2, ad, d2, d3, sgn, rlrr float64
		var lt02, lt10 int
		for i := 0; i < m; i++ {
			j := i + lag
			lv, rv := x[i], x[j]
			dv := u[j] - u[i]
			adv := math.Abs(dv)
			zz += z[i] * z[j]
			rzz += rz[i] * rz[j]
			lr += lv * rv
			l2r += lv * lv * rv
			lr2 += lv * rv * rv
			l2r2 += lv * lv * rv * rv
			ad += adv
			d2 += dv * dv
			d3 += dv * dv * dv
			sgn += signF(dv)
			if adv < 0.02 {
				lt02++
			}
			if adv < 0.10 {
				lt10++
			}
			rlrr += rx[i] * rx[j]
		}
		mf := float64(m)
		feats = append(feats, zz/mf, rzz/mf, lr/mf, l2r/mf, lr2/mf, l2r2/mf, ad/mf, d2/mf, d3/mf, sgn/mf,
			float64(lt02)/mf, float64(lt10)/mf, rlrr/mf)
	}

	for _, a := range [][]float64{x, rx} {
		for _, lag := range []int{1, 2} {
			if n <= lag {
				feats = append(feats, make([]float64, 9)...)
				continue
			}
			m := n - lag
			var lr, l2r, lr2, l2r2, ad, d2, d3, sgn float64
			lt10 := 0
			for i := 0; i < m; i++ {
				lv, rv := a[i], a[i+lag]
				dv := rv - lv
				adv := math.Abs(dv)
				lr += lv * rv
				l2r += lv * lv * rv
				lr2 += lv * rv * rv
				l2r2 += lv * lv * rv * rv
				ad += adv
				d2 += dv * dv
				d3 += dv * dv * dv
				sgn += signF(dv)
				if adv < 0.1 {
					lt10++
				}
			}
			mf := float64(m)
			feats = append(feats, lr/mf, l2r/mf, lr2/mf, l2r2/mf, ad/mf, d2/mf, d3/mf, sgn/mf, float64(lt10)/mf)
		}
		for _, blk := range splitChunks(a, 4) {
			if len(blk) < 2 {
				feats = append(feats, 0, 0, 0, 0)
				continue
			}
			ad := 0.0
			pos := 0
			for i := 0; i < len(blk)-1; i++ {
				df := blk[i+1] - blk[i]
				ad += math.Abs(df)
				if df > 0 {
					pos++
				}
			}
			den := float64(len(blk) - 1)
			feats = append(feats, meanArr(blk), stdArr(blk), ad/den, float64(pos)/den)
		}
		bins := make([]int, n)
		for i := 0; i < n; i++ {
			bins[i] = min(3, max(0, int(math.Floor((a[i]+1.0)*2.0))))
		}
		bCnt := make([]float64, 16)
		for i := 0; i < n-1; i++ {
			bCnt[bins[i]*4+bins[i+1]]++
		}
		bDen := float64(max(n-1, 1))
		for b := 0; b < 16; b++ {
			feats = append(feats, bCnt[b]/bDen)
		}
	}

	if n >= 4 {
		n3 := n - 2
		c3Cnt := make([]int, 27)
		tie3 := 0
		for t := 0; t < n3; t++ {
			a0, a1, a2 := arr[t], arr[t+1], arr[t+2]
			if a0 == a1 || a1 == a2 || a0 == a2 {
				tie3++
			}
			idx3 := ordinalPattern(arr[t : t+3])
			c3Cnt[idx3[0]*9+idx3[1]*3+idx3[2]]++
		}
		for _, p := range stat.perms3 {
			feats = append(feats, float64(c3Cnt[p[0]*9+p[1]*3+p[2]])/float64(n3))
		}
		feats = append(feats, float64(tie3)/float64(n3))

		n4 := n - 3
		c4Cnt := make([]int, 256)
		tie4 := 0
		for t := 0; t < n4; t++ {
			b0, b1, b2, b3 := arr[t], arr[t+1], arr[t+2], arr[t+3]
			if b0 == b1 || b0 == b2 || b0 == b3 || b1 == b2 || b1 == b3 || b2 == b3 {
				tie4++
			}
			idx4 := ordinalPattern(arr[t : t+4])
			c4Cnt[idx4[0]*64+idx4[1]*16+idx4[2]*4+idx4[3]]++
		}
		for _, p := range stat.perms4 {
			feats = append(feats, float64(c4Cnt[p[0]*64+p[1]*16+p[2]*4+p[3]])/float64(n4))
		}
		feats = append(feats, float64(tie4)/float64(n4))
	} else {
		feats = append(feats, make([]float64, 32)...)
	}

	digUnit := make([]int, n)
	digTen := make([]int, n)
	for i, v := range arr {
		digUnit[i] = int(v) % 10
		digTen[i] = (int(v) / 10) % 10
	}
	for _, dig := range [][]int{digUnit, digTen} {
		for _, lag := range []int{1, 2, 4, 8} {
			if n <= lag {
				feats = append(feats, filled(10, 0.1)...)
				continue
			}
			m := n - lag
			bc := make([]float64, 10)
			for i := 0; i < m; i++ {
				bc[((dig[i+lag]-dig[i])%10+10)%10]++
			}
			for d := 0; d < 10; d++ {
				feats = append(feats, bc[d]/float64(m))
			}
		}
	}

	if n >= 3 {
		m := n - 2
		var sProd, sAdiff, sAsum, sAsub float64
		sSgnNeq := 0
		for i := 0; i < m; i++ {
			dz0 := z[i+1] - z[i]
			dz1 := z[i+2] - z[i+1]
			sProd += dz0 * dz1
			sAdiff += math.Abs(dz0) - math.Abs(dz1)
			if signF(dz0) != signF(dz1) {
				sSgnNeq++
			}
			sAsum += math.Abs(dz1 + dz0)
			sAsub += math.Abs(dz1 - dz0)
		}
		mf := float64(m)
		feats = append(feats, sProd/mf, sAdiff/mf, float64(sSgnNeq)/mf, sAsum/mf, sAsub/mf)
	} else {
		feats = append(feats, 0, 0, 0, 0, 0)
	}
	return feats
}

func rootHist(vals []int32, sz int) []float64 {
	c := filled(sz, 0.5)
	for _, v := range vals {
		c[v]++
	}
	tot := float64(len(vals)) + 0.5*float64(sz)
	for i := range c {
		c[i] = math.Sqrt(c[i] / tot)
	}
	return c
}

func extractMarkov1497(arr []int32) []float64 {
	L := len(arr)
	z0 := make([]int32, L)
	bins := make([]int32, L)
	digs := make([]int32, L)
	for i, v := range arr {
		z0[i] = v - 1
		bins[i] = (z0[i] * 16) / 355
		digs[i] = v % 10
	}
	pieces := [][]float64{rootHist(z0, 355)}
	for _, ch := range splitChunks(bins, 4) {
		pieces = append(pieces, rootHist(ch, 16))
	}
	pieces = append(pieces, rootHist(digs, 10))
	for _, lag := range []int{1, 2, 4} {
		if L > lag {
			m := L - lag
			b2 := make([]int32, m)
			d2 := make([]int32, m)
			for i := 0; i < m; i++ {
				b2[i] = 16*bins[i] + bins[i+lag]
				d2[i] = 10*digs[i] + digs[i+lag]
			}
			pieces = append(pieces, rootHist(b2, 256), rootHist(d2, 100))
		} else {
			pieces = append(pieces, filled(256, 1.0/16.0), filled(100, 0.1))
		}
	}
	return concatF64(pieces...)
}

func extractChunk1065(arr []int32) []float64 {
	z0 := make([]int32, len(arr))
	for i, v := range arr {
		z0[i] = v - 1
	}
	chunks := splitChunks(z0, 3)
	a := rootHist(chunks[0], 355)
	b := rootHist(chunks[1], 355)
	c := rootHist(chunks[2], 355)
	out := make([]float64, 1065)
	s3 := 1.0 / math.Sqrt(3.0)
	s2 := 1.0 / math.Sqrt(2.0)
	s6 := 1.0 / math.Sqrt(6.0)
	for i := 0; i < 355; i++ {
		out[i] = (a[i] + b[i] + c[i]) * s3
		out[355+i] = (a[i] - c[i]) * s2
		out[710+i] = (a[i] - 2.0*b[i] + c[i]) * s6
	}
	return out
}
