package modeltrace

// Taboo / sequence-grammar / sparse-event extractors of the ModelTrace v6 engine.
// Line-by-line port of static/fingerprint-core.js.

import "math"

func concatF64(parts ...[]float64) []float64 {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]float64, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func extractTabooFast(arr []int32) []float64 {
	L := len(arr)
	z0 := make([]int, L)
	b32 := make([]int, L)
	b16 := make([]int, L)
	b8 := make([]int, L)
	un := make([]int, L)
	te := make([]int, L)
	hu := make([]int, L)
	dl := make([]int, L)
	m2 := make([]int, L)
	m5 := make([]int, L)
	m8 := make([]int, L)

	cnt355 := make([]float64, dimension)
	cB32 := make([]float64, 32)
	cB16 := make([]float64, 16)
	cB8 := make([]float64, 8)
	cUn := make([]float64, 10)
	cTe := make([]float64, 10)
	cHu := make([]float64, 4)
	cDl := make([]float64, 3)
	cM2 := make([]float64, 2)
	cM5 := make([]float64, 5)
	cM8 := make([]float64, 8)

	for t := 0; t < L; t++ {
		v := int(arr[t])
		z := v - 1
		z0[t] = z
		cnt355[z]++
		b32[t] = (z * 32) / dimension
		cB32[b32[t]]++
		b16[t] = (z * 16) / dimension
		cB16[b16[t]]++
		b8[t] = (z * 8) / dimension
		cB8[b8[t]]++
		un[t] = int(stat.unit[z])
		cUn[un[t]]++
		te[t] = int(stat.ten[z])
		cTe[te[t]]++
		hu[t] = int(stat.hund[z])
		cHu[hu[t]]++
		dl[t] = int(stat.dlen[z])
		cDl[dl[t]]++
		m2[t] = v & 1
		cM2[m2[t]]++
		m5[t] = v % 5
		cM5[m5[t]]++
		m8[t] = v & 7
		cM8[m8[t]]++
	}

	cs355 := make([]float64, dimension+1)
	for z := 0; z < dimension; z++ {
		cs355[z+1] = cs355[z] + cnt355[z]
	}
	denomPairs := math.Max(float64(L*(L-1)), 1.0)
	pairRate := func(cnt []float64) float64 {
		s := 0.0
		for _, c := range cnt {
			s += c * (c - 1.0)
		}
		return s / denomPairs
	}
	e0Disc := []float64{
		pairRate(cnt355), pairRate(cB32), pairRate(cB16), pairRate(cB8),
		pairRate(cUn), pairRate(cTe), pairRate(cHu), pairRate(cDl),
		pairRate(cM2), pairRate(cM5), pairRate(cM8),
	}
	vbDisc := make([]float64, 11)
	for d := 0; d < 11; d++ {
		vbDisc[d] = math.Max(e0Disc[d]*(1.0-e0Disc[d]), 1e-4)
	}
	e0Prox := make([]float64, 5)
	vbProx := make([]float64, 5)
	for ri := 0; ri < 5; ri++ {
		lo, hi := stat.proxLo[ri], stat.proxHi[ri]
		dot := 0.0
		for z := 0; z < dimension; z++ {
			dot += cnt355[z] * (cs355[hi[z]] - cs355[lo[z]])
		}
		e0Prox[ri] = math.Max((dot-float64(L))/denomPairs, 0.0)
		vbProx[ri] = math.Max(e0Prox[ri]*(1.0-e0Prox[ri]), 1e-4)
	}

	maxK := min(36, L-1)
	discOut := make([]float64, 11*18)
	proxOut := make([]float64, 5*18)
	winOut := make([]float64, 35)

	if maxK >= 1 {
		cntDAll := make([]float64, 11*maxK)
		cntPAll := make([]float64, 5*maxK)
		chans := [][]int{z0, b32, b16, b8, un, te, hu, dl, m2, m5, m8}
		for k := 1; k <= maxK; k++ {
			lk := k - 1
			for d := 0; d < 11; d++ {
				ch := chans[d]
				hits := 0
				for t := k; t < L; t++ {
					if ch[t] == ch[t-k] {
						hits++
					}
				}
				cntDAll[d*maxK+lk] = float64(hits)
			}
			var p0, p1, p2, p3, p4 int
			for t := k; t < L; t++ {
				ad := absInt(int(arr[t] - arr[t-k]))
				if ad <= 25 {
					p4++
					if ad <= 12 {
						p3++
						if ad <= 5 {
							p2++
							if ad <= 2 {
								p1++
								if ad <= 1 {
									p0++
								}
							}
						}
					}
				}
			}
			cntPAll[0*maxK+lk] = float64(p0)
			cntPAll[1*maxK+lk] = float64(p1)
			cntPAll[2*maxK+lk] = float64(p2)
			cntPAll[3*maxK+lk] = float64(p3)
			cntPAll[4*maxK+lk] = float64(p4)
		}

		k16 := min(16, maxK)
		for lk := 0; lk < k16; lk++ {
			invNk := 1.0 / float64(L-(lk+1))
			for d := 0; d < 11; d++ {
				discOut[d*18+lk] = (cntDAll[d*maxK+lk]*invNk - e0Disc[d]) / math.Sqrt(vbDisc[d]*invNk+2e-4)
			}
			for ri := 0; ri < 5; ri++ {
				proxOut[ri*18+lk] = (cntPAll[ri*maxK+lk]*invNk - e0Prox[ri]) / math.Sqrt(vbProx[ri]*invNk+2e-4)
			}
		}
		lagBlock := func(kLo, kHi, slot int) {
			sumN := 0.0
			for k := kLo; k <= kHi; k++ {
				sumN += float64(L - k)
			}
			invB := 1.0 / sumN
			for d := 0; d < 11; d++ {
				s := 0.0
				for lk := kLo - 1; lk < kHi; lk++ {
					s += cntDAll[d*maxK+lk]
				}
				discOut[d*18+slot] = (s*invB - e0Disc[d]) / math.Sqrt(vbDisc[d]*invB+2e-4)
			}
			for ri := 0; ri < 5; ri++ {
				s := 0.0
				for lk := kLo - 1; lk < kHi; lk++ {
					s += cntPAll[ri*maxK+lk]
				}
				proxOut[ri*18+slot] = (s*invB - e0Prox[ri]) / math.Sqrt(vbProx[ri]*invB+2e-4)
			}
		}
		if maxK >= 17 {
			lagBlock(17, min(24, maxK), 16)
		}
		if maxK >= 25 {
			lagBlock(25, maxK, 17)
		}

		maxW := min(20, maxK)
		if maxW >= 3 {
			minHit := make([]uint8, L*7)
			for i := range minHit {
				minHit[i] = 99
			}
			for t := 1; t < L; t++ {
				limK := min(maxW, t)
				ro := t * 7
				for k := 1; k <= limK; k++ {
					prev := t - k
					ad := absInt(int(arr[t] - arr[prev]))
					kk := uint8(k)
					if minHit[ro+0] > kk && z0[t] == z0[prev] {
						minHit[ro+0] = kk
					}
					if minHit[ro+1] > kk && ad <= 2 {
						minHit[ro+1] = kk
					}
					if minHit[ro+2] > kk && ad <= 5 {
						minHit[ro+2] = kk
					}
					if minHit[ro+3] > kk && ad <= 12 {
						minHit[ro+3] = kk
					}
					if minHit[ro+4] > kk && un[t] == un[prev] {
						minHit[ro+4] = kk
					}
					if minHit[ro+5] > kk && te[t] == te[prev] {
						minHit[ro+5] = kk
					}
					if minHit[ro+6] > kk && b16[t] == b16[prev] {
						minHit[ro+6] = kk
					}
				}
			}
			baseEs := []float64{e0Disc[0], e0Prox[1], e0Prox[2], e0Prox[3], e0Disc[4], e0Disc[5], e0Disc[2]}
			oneMinusE := make([]float64, 7)
			for i, e := range baseEs {
				oneMinusE[i] = 1.0 - math.Min(0.999, math.Max(0.0, e))
			}
			posW := 0
			for _, W := range []int{3, 5, 8, 12, 20} {
				if L > W {
					nw := float64(L - W)
					for ch := 0; ch < 7; ch++ {
						hits := 0
						for t := W; t < L; t++ {
							if int(minHit[t*7+ch]) <= W {
								hits++
							}
						}
						obsW := float64(hits) / nw
						ew := 1.0 - math.Pow(oneMinusE[ch], float64(W))
						vw := math.Max(ew*(1.0-ew), 1e-4)
						winOut[posW+ch] = (obsW - ew) / math.Sqrt(vw/nw+5e-4)
					}
				}
				posW += 7
			}
		}
	}
	return concatF64(discOut, proxOut, winOut)
}

func liftTriples(cnt []float64, p []float64, n int, invL2 float64) []float64 {
	out := make([]float64, n*n*n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			pij := p[i] * p[j]
			for k := 0; k < n; k++ {
				idx := (i*n+j)*n + k
				ex := pij * p[k]
				out[idx] = (cnt[idx]*invL2 - ex) / math.Sqrt(ex*invL2+1e-3)
			}
		}
	}
	return out
}

func filled(n int, v float64) []float64 {
	out := make([]float64, n)
	if v != 0 {
		for i := range out {
			out[i] = v
		}
	}
	return out
}

func extractSeqGrammar(arr []int32) []float64 {
	L := len(arr)
	z0 := make([]int, L)
	b16 := make([]int, L)
	un := make([]int, L)
	te := make([]int, L)
	hu := make([]int, L)
	dl := make([]int, L)
	ds := make([]int, L)
	m5 := make([]int, L)
	m2I := make([]int, L)
	cDl := make([]float64, 3)
	cHu := make([]float64, 4)
	cDs := make([]float64, 20)

	nGe10 := 0
	for t := 0; t < L; t++ {
		v := int(arr[t])
		z := v - 1
		z0[t] = z
		b16[t] = (z * 16) / dimension
		un[t] = int(stat.unit[z])
		te[t] = int(stat.ten[z])
		hu[t] = int(stat.hund[z])
		dl[t] = int(stat.dlen[z])
		ds[t] = int(stat.dsum[z]) - 1
		m5[t] = v % 5
		m2I[t] = v & 1
		cDl[dl[t]]++
		cHu[hu[t]]++
		cDs[ds[t]]++
		if v >= 10 {
			nGe10++
		}
	}

	var parts [][]float64
	lagPair := func(ch []int, lag, n, minL int) []float64 {
		if L > minL {
			return indepRes2(ch[:L-lag], ch[lag:], n, n)
		}
		return make([]float64, n*n)
	}
	parts = append(parts,
		lagPair(b16, 1, 16, 1), lagPair(b16, 2, 16, 2),
		lagPair(un, 1, 10, 1), lagPair(un, 2, 10, 2))

	cntDl3 := make([]float64, 27)
	cntHu3 := make([]float64, 64)
	if L >= 3 {
		parts = append(parts, indepRes2(dl[:L-1], dl[1:], 3, 3))
		invDlDen := 1.0 / (float64(L) + 1.5)
		pDl := make([]float64, 3)
		for i, c := range cDl {
			pDl[i] = (c + 0.5) * invDlDen
		}
		for t := 0; t < L-2; t++ {
			cntDl3[(dl[t]*3+dl[t+1])*3+dl[t+2]]++
		}
		invL2 := 1.0 / float64(L-2)
		parts = append(parts, liftTriples(cntDl3, pDl, 3, invL2))

		parts = append(parts, indepRes2(hu[:L-1], hu[1:], 4, 4), indepRes2(hu[:L-2], hu[2:], 4, 4))
		invHuDen := 1.0 / (float64(L) + 2.0)
		pHu := make([]float64, 4)
		for i, c := range cHu {
			pHu[i] = (c + 0.5) * invHuDen
		}
		for t := 0; t < L-2; t++ {
			cntHu3[(hu[t]*4+hu[t+1])*4+hu[t+2]]++
		}
		parts = append(parts, liftTriples(cntHu3, pHu, 4, invL2))
	} else {
		parts = append(parts, make([]float64, 132))
	}

	teGe := make([]int, 0, nGe10)
	unGe := make([]int, 0, nGe10)
	for t := 0; t < L; t++ {
		if arr[t] >= 10 {
			teGe = append(teGe, te[t])
			unGe = append(unGe, un[t])
		}
	}
	if nGe10 >= 5 {
		parts = append(parts, indepRes2(teGe, unGe, 10, 10))
	} else {
		parts = append(parts, make([]float64, 100))
	}

	if L >= 3 {
		parts = append(parts, indepRes2(m5[:L-1], m5[1:], 5, 5), hellingerCounts(cDs, 0.15))
	} else {
		parts = append(parts, make([]float64, 45))
	}

	a9 := make([]float64, 9*L)
	for t := 0; t < L; t++ {
		z := z0[t]
		odd := m2I[t]
		isM5 := m5[t] == 0
		a9[0*L+t] = float64(odd)
		if isM5 {
			a9[1*L+t] = 1.0
		}
		if un[t] == 0 {
			a9[2*L+t] = 1.0
		}
		if odd == 1 && !isM5 {
			a9[3*L+t] = 1.0
		}
		a9[4*L+t] = stat.isPrime[z]
		a9[5*L+t] = stat.isRepdigit[z]
		a9[6*L+t] = stat.isPalin[z]
		a9[7*L+t] = stat.isAsc[z]
		a9[8*L+t] = stat.isDesc[z]
	}
	lex18 := make([]float64, 18)
	for r := 0; r < 9; r++ {
		ro := r * L
		s := 0.0
		for t := 0; t < L; t++ {
			s += a9[ro+t]
		}
		mv := 0.0
		if L > 0 {
			mv = s / float64(L)
		}
		ac := 0.0
		if L >= 2 {
			sp := 0.0
			for t := 0; t < L-1; t++ {
				sp += a9[ro+t] * a9[ro+t+1]
			}
			c1 := sp/float64(L-1) - mv*mv
			ac = c1 / math.Sqrt(math.Max(mv*(1.0-mv), 1e-3)/float64(L-1)+1e-3)
		}
		lex18[2*r] = mv
		lex18[2*r+1] = ac
	}

	var cntAllOdd, cntAllEven, cntUnEqTe, cntGe100Dup, cntMod25, cntMod12 int
	for t := 0; t < L; t++ {
		v := int(arr[t])
		uo := un[t] & 1
		to := te[t] & 1
		ho := hu[t] & 1
		var ao, ae int
		switch {
		case v >= 100:
			ao = uo & to & ho
			ae = (1 - uo) & (1 - to) & (1 - ho)
		case v >= 10:
			ao = uo & to
			ae = (1 - uo) & (1 - to)
		default:
			ao = uo
			ae = 1 - uo
		}
		if ao != 0 {
			cntAllOdd++
		}
		if ae != 0 {
			cntAllEven++
		}
		if un[t] == te[t] {
			cntUnEqTe++
		}
		if v >= 100 && (hu[t] == te[t] || te[t] == un[t] || hu[t] == un[t]) {
			cntGe100Dup++
		}
		if v%25 == 0 {
			cntMod25++
		}
		if v%12 == 0 {
			cntMod12++
		}
	}
	invL := 1.0 / math.Max(float64(L), 1)
	unEqTe := 0.0
	if L > 0 {
		unEqTe = float64(cntUnEqTe) * invL
	}
	lexTail := []float64{
		float64(cntAllOdd) * invL,
		float64(cntAllEven) * invL,
		unEqTe,
		float64(cntGe100Dup) * invL,
		float64(cntMod25) * invL,
		float64(cntMod12) * invL,
	}
	parts = append(parts, lex18, lexTail)

	parts = append(parts, hellingerCounts(cDl, 0.25))
	if L >= 4 {
		cDl2 := make([]float64, 9)
		cDl4 := make([]float64, 81)
		for t := 0; t < L-1; t++ {
			cDl2[dl[t]*3+dl[t+1]]++
		}
		for t := 0; t < L-3; t++ {
			cDl4[((dl[t]*3+dl[t+1])*3+dl[t+2])*3+dl[t+3]]++
		}
		parts = append(parts, hellingerCounts(cDl2, 0.20), hellingerCounts(cntDl3, 0.12), hellingerCounts(cDl4, 0.06))
	} else {
		parts = append(parts, make([]float64, 117))
	}

	if L >= 3 {
		cHu2L1 := make([]float64, 16)
		cHu2L2 := make([]float64, 16)
		for t := 0; t < L-1; t++ {
			cHu2L1[hu[t]*4+hu[t+1]]++
		}
		for t := 0; t < L-2; t++ {
			cHu2L2[hu[t]*4+hu[t+2]]++
		}
		parts = append(parts, hellingerCounts(cHu2L1, 0.15), hellingerCounts(cHu2L2, 0.15), hellingerCounts(cntHu3, 0.08))
	} else {
		parts = append(parts, make([]float64, 96))
	}

	if nGe10 >= 5 {
		cTeUn := make([]float64, 100)
		for i := 0; i < nGe10; i++ {
			cTeUn[teGe[i]*10+unGe[i]]++
		}
		parts = append(parts, hellingerCounts(cTeUn, 0.08))
	} else {
		parts = append(parts, filled(100, 0.1))
	}

	if L >= 4 {
		cM23 := make([]float64, 8)
		cM24 := make([]float64, 16)
		for t := 0; t < L-2; t++ {
			cM23[(m2I[t]*2+m2I[t+1])*2+m2I[t+2]]++
		}
		for t := 0; t < L-3; t++ {
			cM24[((m2I[t]*2+m2I[t+1])*2+m2I[t+2])*2+m2I[t+3]]++
		}
		m3Arr := make([]int, L)
		m4Arr := make([]int, L)
		for t, v := range arr {
			m3Arr[t] = int(v) % 3
			m4Arr[t] = int(v) & 3
		}
		cDsDiff := make([]float64, 24)
		for t := 0; t < L-1; t++ {
			dd := min(23, max(0, ds[t+1]-ds[t]+12))
			cDsDiff[dd]++
		}
		parts = append(parts,
			hellingerCounts(cM23, 0.20),
			hellingerCounts(cM24, 0.15),
			indepRes2(m3Arr[:L-1], m3Arr[1:], 3, 3),
			indepRes2(m4Arr[:L-1], m4Arr[1:], 4, 4)[:15],
			hellingerCounts(cDsDiff, 0.15),
		)
	} else {
		parts = append(parts, make([]float64, 72))
	}
	return concatF64(parts...)
}

type sparseVec struct {
	idx []int32
	val []float64
}

func extractSparseSeqEvents(arr []int32) sparseVec {
	L := len(arr)
	if L < 2 {
		return sparseVec{}
	}
	z0 := make([]int32, L)
	b32 := make([]int32, L)
	for t := 0; t < L; t++ {
		z := arr[t] - 1
		z0[t] = z
		b32[t] = (z * 32) / dimension
	}
	n1 := L - 1
	if L < 4 {
		ev1 := make([]int32, 3*n1)
		for t := 0; t < n1; t++ {
			ev1[t] = z0[t]*dimension + z0[t+1]
			ev1[n1+t] = 126025 + b32[t]*dimension + z0[t+1]
			ev1[2*n1+t] = 137385 + z0[t]*32 + b32[t+1]
		}
		idx, cnt := buildUniqueSortedCounts(ev1)
		val := make([]float64, len(cnt))
		for i := range val {
			val[i] = cnt[i] / float64(n1)
		}
		return sparseVec{idx: idx, val: val}
	}

	b16 := make([]int32, L)
	b8 := make([]int32, L)
	un := make([]int32, L)
	te := make([]int32, L)
	dl := make([]int32, L)
	for t := 0; t < L; t++ {
		z := z0[t]
		b16[t] = (z * 16) / dimension
		b8[t] = (z * 8) / dimension
		un[t] = stat.unit[z]
		te[t] = stat.ten[z]
		dl[t] = stat.dlen[z]
	}

	gL1 := make([]int32, 7*n1)
	for t := 0; t < n1; t++ {
		d1 := arr[t+1] - arr[t]
		gL1[t] = z0[t]*dimension + z0[t+1]
		gL1[n1+t] = 126025 + b32[t]*dimension + z0[t+1]
		gL1[2*n1+t] = 137385 + z0[t]*32 + b32[t+1]
		gL1[3*n1+t] = 171465 + b32[t]*32 + b32[t+1]
		gL1[4*n1+t] = 173769 + d1 + 354
		gL1[5*n1+t] = 175187 + b32[t]*28 + stat.stepLut[d1+354]
		gL1[6*n1+t] = 177595 + (te[t]*10+un[t])*10 + te[t+1]
	}
	n2 := L - 2
	gL2 := make([]int32, 7*n2)
	for t := 0; t < n2; t++ {
		d2 := arr[t+2] - arr[t]
		gL2[t] = 148745 + b32[t]*dimension + z0[t+2]
		gL2[n2+t] = 160105 + z0[t]*32 + b32[t+2]
		gL2[2*n2+t] = 172489 + b32[t]*32 + b32[t+2]
		gL2[3*n2+t] = 174478 + d2 + 354
		gL2[4*n2+t] = 176083 + (b8[t]*8+b8[t+1])*8 + b8[t+2]
		gL2[5*n2+t] = 176595 + (un[t]*10+un[t+1])*10 + un[t+2]
		gL2[6*n2+t] = 178595 + (dl[t]*3+dl[t+1])*3 + dl[t+2]
	}
	n3 := L - 3
	gL3 := make([]int32, n3)
	for t := 0; t < n3; t++ {
		gL3[t] = 173513 + b16[t]*16 + b16[t+3]
	}

	i1x, c1 := buildUniqueSortedCounts(gL1)
	i2x, c2 := buildUniqueSortedCounts(gL2)
	i3x, c3 := buildUniqueSortedCounts(gL3)
	tot := len(i1x) + len(i2x) + len(i3x)
	cIdx := make([]int32, tot)
	cVal := make([]float64, tot)
	const sentinel = int32(0x7fffffff)
	var a, b, c int
	for p := 0; p < tot; p++ {
		k1, k2, k3 := sentinel, sentinel, sentinel
		if a < len(i1x) {
			k1 = i1x[a]
		}
		if b < len(i2x) {
			k2 = i2x[b]
		}
		if c < len(i3x) {
			k3 = i3x[c]
		}
		switch {
		case k1 <= k2 && k1 <= k3:
			cIdx[p] = k1
			cVal[p] = c1[a] / float64(n1)
			a++
		case k2 <= k1 && k2 <= k3:
			cIdx[p] = k2
			cVal[p] = c2[b] / float64(n2)
			b++
		default:
			cIdx[p] = k3
			cVal[p] = c3[c] / float64(n3)
			c++
		}
	}
	return sparseVec{idx: cIdx, val: cVal}
}
