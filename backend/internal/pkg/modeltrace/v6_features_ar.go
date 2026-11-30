package modeltrace

// AR-Fisher residual features and Plackett-Luce rank scoring of the
// ModelTrace v6 engine. Line-by-line port of static/fingerprint-core.js.

import "math"

func extractArFisher(arr []int32, beta0, alpha0, mBase []float64) []float64 {
	L := len(arr)
	Lf := float64(L)
	z0 := make([]int, L)
	for i, v := range arr {
		z0[i] = int(v) - 1
	}

	occCur := make([]int, dimension)
	lastSeen := make([]int, dimension)
	for i := range lastSeen {
		lastSeen[i] = -10000
	}
	occC := make([]int8, L*dimension)
	lagB := make([]int8, L*dimension)
	for t := 0; t < L; t++ {
		ro := t * dimension
		for c := 0; c < dimension; c++ {
			occC[ro+c] = int8(min(occCur[c], 2))
			lg := min(max(t-lastSeen[c], 0), 51)
			lagB[ro+c] = stat.lagLut[lg]
		}
		zt := z0[t]
		occCur[zt]++
		lastSeen[zt] = t
	}

	aHi := alpha0[11:]
	lagWLut := [7]float64{0, aHi[0], aHi[1], aHi[2], aHi[3], aHi[4], aHi[5]}
	occWLut := [3]float64{0, aHi[6], aHi[6] + aHi[7]}
	aAp := aHi[8]

	P := make([]float64, L*dimension)
	cPad := make([]float64, L*(dimension+1))
	surprisal := make([]float64, L)
	stepEnt := make([]float64, L)
	uMid := make([]float64, L)
	xPit := make([]float64, L)

	var apLo, apHi []int
	if L >= 3 {
		apLo = make([]int, L-2)
		apHi = make([]int, L-2)
		for t := 2; t < L; t++ {
			targ := 2*z0[t-1] - z0[t-2]
			apLo[t-2] = min(dimension, max(0, targ-2))
			apHi[t-2] = min(dimension, max(0, targ+3))
		}
	}

	rowLogits := make([]float64, dimension)
	for t := 0; t < L; t++ {
		ro := t * dimension
		for c := 0; c < dimension; c++ {
			base := 0.0
			if t == 0 {
				base = beta0[c]
			} else {
				base = mBase[z0[t-1]*dimension+c]
			}
			rowLogits[c] = lagWLut[lagB[ro+c]] + occWLut[occC[ro+c]] + base
		}
		if t >= 2 && aAp != 0.0 {
			targ := 2*z0[t-1] - z0[t-2]
			loC := max(0, targ-2)
			hiC := min(dimension, targ+3)
			for c := loC; c < hiC; c++ {
				rowLogits[c] += aAp
			}
		}
		lse := logsumexp1d(rowLogits)
		ent, cs := 0.0, 0.0
		co := t * (dimension + 1)
		cPad[co] = 0
		for c := 0; c < dimension; c++ {
			pv := math.Exp(rowLogits[c] - lse)
			P[ro+c] = pv
			cs += pv
			cPad[co+c+1] = cs
			ent -= pv * math.Log(math.Max(pv, 1e-12))
		}
		zt := z0[t]
		pCh := P[ro+zt]
		surprisal[t] = -math.Log(math.Max(pCh, 1e-12))
		stepEnt[t] = ent
		um := cPad[co+zt+1] - 0.5*pCh
		uMid[t] = um
		xPit[t] = 2.0*um - 1.0
	}

	rsum := func(t, loIdx, hiIdx int) float64 {
		loC := min(dimension, max(0, loIdx))
		hiC := min(dimension, max(0, hiIdx))
		return math.Max(cPad[t*(dimension+1)+hiC]-cPad[t*(dimension+1)+loC], 0.0)
	}

	obsD := make([]float64, L*20)
	expD := make([]float64, L*20)
	varD := make([]float64, L*20)
	for t := 0; t < L; t++ {
		ro := t * dimension
		doff := t * 20
		zt := z0[t]

		if t >= 1 {
			u := z0[t-1]
			bo := (u*dimension + zt) * 11
			copy(obsD[doff:doff+11], stat.markovB[bo:bo+11])

			expD[doff+0] = P[ro+u]
			expD[doff+1] = rsum(t, u-1, u) + rsum(t, u+1, u+2)
			expD[doff+2] = rsum(t, u-2, u-1) + rsum(t, u+2, u+3)
			expD[doff+3] = rsum(t, u-5, u-2) + rsum(t, u+3, u+6)
			expD[doff+4] = rsum(t, u-12, u-5) + rsum(t, u+6, u+13)
			expD[doff+5] = rsum(t, u-30, u-12) + rsum(t, u+13, u+31)

			eDist, eDist2 := 0.0, 0.0
			var pm10 [10]float64
			var pd100 [4]float64
			uOff := u * dimension
			for c := 0; c < dimension; c++ {
				pv := P[ro+c]
				eDist += pv * stat.distMat[uOff+c]
				eDist2 += pv * stat.distSqMat[uOff+c]
				pm10[c%10] += pv
				pd100[c/100] += pv
			}
			expD[doff+6] = eDist
			expD[doff+7] = rsum(t, u+1, dimension)
			expD[doff+8] = pm10[u%10]
			expD[doff+9] = pm10[(u+1)%10]
			expD[doff+10] = pd100[u/100]

			for k := 0; k < 11; k++ {
				em := expD[doff+k]
				em2 := em
				if k == 6 {
					em2 = eDist2
				}
				varD[doff+k] = math.Max(em2-em*em, 0.0)
			}
		}

		lbCh := lagB[ro+zt]
		ocCh := occC[ro+zt]
		for bID := int8(1); bID <= 6; bID++ {
			if lbCh == bID {
				obsD[doff+10+int(bID)] = 1.0
			} else {
				obsD[doff+10+int(bID)] = 0.0
			}
		}
		if ocCh >= 1 {
			obsD[doff+17] = 1.0
		} else {
			obsD[doff+17] = 0.0
		}
		if ocCh >= 2 {
			obsD[doff+18] = 1.0
		} else {
			obsD[doff+18] = 0.0
		}

		var lagGrid [7]float64
		var occGrid [3]float64
		for c := 0; c < dimension; c++ {
			pv := P[ro+c]
			lagGrid[lagB[ro+c]] += pv
			occGrid[occC[ro+c]] += pv
		}
		for bID := 1; bID <= 6; bID++ {
			expD[doff+10+bID] = lagGrid[bID]
		}
		expD[doff+17] = occGrid[1] + occGrid[2]
		expD[doff+18] = occGrid[2]

		if t >= 2 {
			loA := apLo[t-2]
			hiA := apHi[t-2]
			if zt >= loA && zt < hiA {
				obsD[doff+19] = 1.0
			}
			expD[doff+19] = cPad[t*(dimension+1)+hiA] - cPad[t*(dimension+1)+loA]
		}
		for k := 11; k < 20; k++ {
			eh := expD[doff+k]
			varD[doff+k] = math.Max(eh*(1.0-eh), 0.0)
		}
	}

	out := make([]float64, 0, dimension*3+20*3+23)
	dynParts := make([][]float64, 0, 3)
	for _, tau := range []float64{32.0, 128.0, 1e10} {
		w := make([]float64, L)
		w2 := make([]float64, L)
		for t := 0; t < L; t++ {
			wt := math.Exp(-float64(t) / tau)
			w[t] = wt
			w2[t] = wt * wt
		}
		obsTw := make([]float64, dimension)
		expTw := make([]float64, dimension)
		varTw := make([]float64, dimension)
		for t := 0; t < L; t++ {
			wt, w2t := w[t], w2[t]
			obsTw[z0[t]] += wt
			ro := t * dimension
			for c := 0; c < dimension; c++ {
				pv := P[ro+c]
				expTw[c] += wt * pv
				varTw[c] += w2t * pv * (1.0 - pv)
			}
		}
		for c := 0; c < dimension; c++ {
			out = append(out, (obsTw[c]-expTw[c])/math.Sqrt(varTw[c]+0.10))
		}
		dynVec := make([]float64, 20)
		for k := 0; k < 20; k++ {
			rSum, vSum := 0.0, 0.0
			for t := 0; t < L; t++ {
				idx := t*20 + k
				rSum += w[t] * (obsD[idx] - expD[idx])
				vSum += w2[t] * varD[idx]
			}
			dynVec[k] = rSum / math.Sqrt(vSum+0.05)
		}
		dynParts = append(dynParts, dynVec)
	}
	for _, dv := range dynParts {
		out = append(out, dv...)
	}

	sMean := meanArr(surprisal)
	sStd := stdArr(surprisal)
	sQ := quantileLinear(surprisal, []float64{0.1, 0.25, 0.5, 0.75, 0.9})
	sTail := make([]float64, 0, 4)
	for _, thr := range []float64{4.5, 5.5, 6.5, 7.5} {
		c := 0
		for t := 0; t < L; t++ {
			if surprisal[t] > thr {
				c++
			}
		}
		sTail = append(sTail, float64(c)/Lf)
	}
	sMinusE := make([]float64, L)
	var p1, p2, p3, p4 float64
	var uLt05, uGt95 int
	for t := 0; t < L; t++ {
		sMinusE[t] = surprisal[t] - stepEnt[t]
		xp := xPit[t]
		xp2 := xp * xp
		p1 += xp
		p2 += 0.5 * (3.0*xp2 - 1.0)
		p3 += 0.5 * (5.0*xp2*xp - 3.0*xp)
		p4 += 0.125 * (35.0*xp2*xp2 - 30.0*xp2 + 3.0)
		if uMid[t] < 0.05 {
			uLt05++
		}
		if uMid[t] > 0.95 {
			uGt95++
		}
	}
	acS, acX := 0.0, 0.0
	if L >= 4 && sStd > 1e-8 {
		acS = corrcoef1d(surprisal[:L-1], surprisal[1:])
	}
	if L >= 4 && stdArr(xPit) > 1e-8 {
		acX = corrcoef1d(xPit[:L-1], xPit[1:])
	}
	out = append(out, sMean, sStd)
	out = append(out, sQ...)
	out = append(out, sTail...)
	out = append(out,
		meanArr(stepEnt), stdArr(stepEnt), meanArr(sMinusE),
		p1/Lf, p2/Lf, p3/Lf, p4/Lf,
		float64(uLt05)/Lf, float64(uGt95)/Lf,
		acS, acX, math.Log(Lf/300.0))
	return out
}

// scorePlRankOnePortable returns per-class Plackett-Luce scores and the
// shared-population score. coefs is M x 355 row-major.
func scorePlRankOnePortable(coefs []float64, M int, shared []float64, order []int32) ([]float64, float64) {
	var unobs [dimension]bool
	for i := range unobs {
		unobs[i] = true
	}
	for _, o := range order {
		unobs[o] = false
	}
	anyUnobs := false
	for _, u := range unobs {
		if u {
			anyUnobs = true
			break
		}
	}
	nO := len(order)
	sc := make([]float64, M+1)
	for r := 0; r <= M; r++ {
		row := shared
		if r < M {
			row = coefs[r*dimension : (r+1)*dimension]
		}
		outside := math.Inf(-1)
		if anyUnobs {
			mx := math.Inf(-1)
			for z := 0; z < dimension; z++ {
				if unobs[z] && row[z] > mx {
					mx = row[z]
				}
			}
			s := 0.0
			for z := 0; z < dimension; z++ {
				if unobs[z] {
					s += math.Exp(row[z] - mx)
				}
			}
			outside = mx + math.Log(s)
		}
		suf := row[order[nO-1]]
		lossSum := logaddexp(suf, outside) - suf
		for t := nO - 2; t >= 0; t-- {
			ch := row[order[t]]
			suf = logaddexp(suf, ch)
			lossSum += logaddexp(suf, outside) - ch
		}
		sc[r] = -(lossSum / float64(nO))
	}
	return sc[:M], sc[M]
}
