package modeltrace

// CDF / residual / sibling feature extractors of the ModelTrace v6 engine.
// Line-by-line port of static/fingerprint-core.js (section 4, first half).

import (
	"math"
	"sort"
)

func distinctOrder(arr []int32) []int32 {
	var seen [dimension]bool
	tmp := make([]int32, 0, dimension)
	for _, v := range arr {
		z := v - 1
		if z >= 0 && z < dimension && !seen[z] {
			seen[z] = true
			tmp = append(tmp, z)
		}
	}
	return tmp
}

func decayWeights(n int, tau float64, normalize bool) []float64 {
	w := make([]float64, n)
	ws := 0.0
	for i := 0; i < n; i++ {
		w[i] = math.Exp(-float64(i) / tau)
		ws += w[i]
	}
	if normalize {
		for i := range w {
			w[i] /= ws
		}
	}
	return w
}

func precomputeCdfMarg99(arr []int32) []float64 {
	L := len(arr)
	out := make([]float64, 0, 99)
	taus := [3]float64{16.0, 64.0, 1e9}
	for _, tau := range taus {
		w := decayWeights(L, tau, true)
		for c := 0; c < 29; c++ {
			acc := 0.0
			for i := 0; i < L; i++ {
				acc += w[i] * stat.margBasis[int(arr[i]-1)*29+c]
			}
			out = append(out, acc)
		}
	}
	Lj := L - 1
	for _, tau := range taus {
		w := decayWeights(max(Lj, 0), tau, true)
		for pwr := 1; pwr <= 4; pwr++ {
			acc := 0.0
			for i := 0; i < Lj; i++ {
				dj := math.Abs(float64(arr[i+1]-arr[i])) / 355.0
				acc += w[i] * math.Pow(dj, float64(pwr))
			}
			out = append(out, acc)
		}
	}
	return out
}

func fastExtractCdf225(order []int32, marg99, hazard []float64) []float64 {
	n := len(order)
	out := make([]float64, 0, 225)

	hSum := 0.0
	var wbSum, wb2Sum [32]float64
	for z := 0; z < 355; z++ {
		hz := hazard[z]
		hSum += hz
		bo := z * 32
		for c := 0; c < 32; c++ {
			b := stat.resBasis[bo+c]
			wbSum[c] += hz * b
			wb2Sum[c] += hz * b * b
		}
	}

	total := make([]float64, n)
	cumChosen := 0.0
	for t := 0; t < n; t++ {
		total[t] = math.Max(hSum-cumChosen, 1e-9)
		cumChosen += hazard[order[t]]
	}

	residual := make([]float64, n*32)
	variance := make([]float64, n*32)
	var already, already2 [32]float64
	for t := 0; t < n; t++ {
		z := int(order[t])
		hz := hazard[z]
		tot := total[t]
		bo := z * 32
		ro := t * 32
		for c := 0; c < 32; c++ {
			b := stat.resBasis[bo+c]
			ex := (wbSum[c] - already[c]) / tot
			vr := math.Max((wb2Sum[c]-already2[c])/tot-ex*ex, 0.0)
			residual[ro+c] = b - ex
			variance[ro+c] = vr
			already[c] += hz * b
			already2[c] += hz * b * b
		}
	}

	for _, tau := range resScales {
		w := make([]float64, n)
		w2 := make([]float64, n)
		for t := 0; t < n; t++ {
			wt := math.Exp(-float64(t) / tau)
			w[t] = wt
			w2[t] = wt * wt
		}
		for c := 0; c < 32; c++ {
			num, vsum := 0.0, 0.0
			for t := 0; t < n; t++ {
				num += w[t] * residual[t*32+c]
				vsum += w2[t] * variance[t*32+c]
			}
			out = append(out, num/math.Sqrt(vsum+0.1))
		}
	}
	out = append(out, marg99[:99]...)

	rankPos := make([]int, 355)
	for i := range rankPos {
		rankPos[i] = n
	}
	for t := 0; t < n; t++ {
		rankPos[order[t]] = t
	}

	prob := make([]float64, n*355)
	for t := 0; t < n; t++ {
		tot := total[t]
		po := t * 355
		pSum := 0.0
		for z := 0; z < 355; z++ {
			if t <= rankPos[z] {
				pv := hazard[z] / tot
				prob[po+z] = pv
				pSum += pv
			}
		}
		for z := 0; z < 355; z++ {
			prob[po+z] /= pSum
		}
	}

	hPermIdx := make([]int, 355)
	for i := range hPermIdx {
		hPermIdx[i] = i
	}
	sort.SliceStable(hPermIdx, func(a, b int) bool {
		ha, hb := hazard[hPermIdx[a]], hazard[hPermIdx[b]]
		if ha != hb {
			return ha < hb
		}
		return hPermIdx[a] < hPermIdx[b]
	})
	invHPerm := make([]int, 355)
	for i := 0; i < 355; i++ {
		invHPerm[hPermIdx[i]] = i
	}

	uMat := make([]float64, n*5)
	sMat := make([]float64, n*5)
	for pi := 0; pi < 3; pi++ {
		perm := stat.cdfPerms[pi]
		invP := stat.invCdfPerms[pi]
		for t := 0; t < n; t++ {
			po := t * 355
			targetIdx := int(invP[order[t]])
			cs := 0.0
			for j := 0; j <= targetIdx; j++ {
				cs += prob[po+int(perm[j])]
			}
			uMat[t*5+pi] = cs
			sMat[t*5+pi] = prob[po+int(perm[targetIdx])]
		}
	}
	for t := 0; t < n; t++ {
		prev := 177
		if t > 0 {
			prev = int(order[t-1])
		}
		joOff := prev * 355
		targetIdx := int(stat.invJumpOrder[joOff+int(order[t])])
		po := t * 355
		cs := 0.0
		for j := 0; j <= targetIdx; j++ {
			cs += prob[po+int(stat.jumpOrder[joOff+j])]
		}
		uMat[t*5+3] = cs
		sMat[t*5+3] = prob[po+int(stat.jumpOrder[joOff+targetIdx])]
	}
	for t := 0; t < n; t++ {
		po := t * 355
		targetIdx := invHPerm[order[t]]
		cs := 0.0
		for j := 0; j <= targetIdx; j++ {
			cs += prob[po+hPermIdx[j]]
		}
		uMat[t*5+4] = cs
		sMat[t*5+4] = prob[po+hPermIdx[targetIdx]]
	}

	m5 := n * 5
	hi := make([]float64, m5)
	lo := make([]float64, m5)
	for i := 0; i < m5; i++ {
		hi[i] = 2.0*uMat[i] - 1.0
		lo[i] = 2.0*(uMat[i]-sMat[i]) - 1.0
	}
	ones := make([]float64, m5)
	for i := range ones {
		ones[i] = 1.0
	}
	pHi := [][]float64{ones, hi}
	pLo := [][]float64{ones, lo}
	for k := 1; k < 7; k++ {
		nextHi := make([]float64, m5)
		nextLo := make([]float64, m5)
		c1 := 2.0*float64(k) + 1.0
		invKp1 := 1.0 / (float64(k) + 1.0)
		for i := 0; i < m5; i++ {
			nextHi[i] = (c1*hi[i]*pHi[k][i] - float64(k)*pHi[k-1][i]) * invKp1
			nextLo[i] = (c1*lo[i]*pLo[k][i] - float64(k)*pLo[k-1][i]) * invKp1
		}
		pHi = append(pHi, nextHi)
		pLo = append(pLo, nextLo)
	}

	w16 := make([]float64, n)
	w16SqSum := 0.0
	for t := 0; t < n; t++ {
		wt := math.Exp(-float64(t) / 16.0)
		w16[t] = wt
		w16SqSum += wt * wt
	}
	var pitMat [30]float64
	for deg := 1; deg <= 6; deg++ {
		denomD := 2.0 * (2.0*float64(deg) + 1.0)
		normD := math.Sqrt(w16SqSum/(2.0*float64(deg)+1.0) + 0.1)
		phiP, phiM := pHi[deg+1], pHi[deg-1]
		ploP, ploM := pLo[deg+1], pLo[deg-1]
		for pi := 0; pi < 5; pi++ {
			acc := 0.0
			for t := 0; t < n; t++ {
				idx := t*5 + pi
				invS := 1.0 / math.Max(sMat[idx], 1e-12)
				coordVal := ((phiP[idx] - phiM[idx]) - (ploP[idx] - ploM[idx])) / denomD * invS
				acc += w16[t] * coordVal
			}
			pitMat[pi*6+(deg-1)] = acc / normD
		}
	}
	out = append(out, pitMat[:]...)
	return out
}

// hazardResidual is the shared "remaining-mass" residual used by
// fastFullResidual and extractSiblingOpen.
func hazardResidual(order []int32, hazard []float64, totalFloor float64, taus []float64, varOffset float64, out []float64) []float64 {
	n := len(order)
	hSum := 0.0
	for z := 0; z < dimension; z++ {
		hSum += hazard[z]
	}
	total := make([]float64, n)
	cum := 0.0
	for t := 0; t < n; t++ {
		total[t] = math.Max(hSum-cum, totalFloor)
		cum += hazard[order[t]]
	}
	mSteps := make([]int, dimension)
	for i := range mSteps {
		mSteps[i] = n
	}
	for t := 0; t < n; t++ {
		mSteps[order[t]] = t + 1
	}
	for _, tau := range taus {
		w := make([]float64, n)
		A := make([]float64, n+1)
		B := make([]float64, n+1)
		C := make([]float64, n+1)
		for t := 0; t < n; t++ {
			wt := math.Exp(-float64(t) / tau)
			w2 := wt * wt
			tot := total[t]
			w[t] = wt
			A[t+1] = A[t] + wt/tot
			B[t+1] = B[t] + w2/tot
			C[t+1] = C[t] + w2/(tot*tot)
		}
		num := make([]float64, dimension)
		for z := 0; z < dimension; z++ {
			num[z] = -hazard[z] * A[mSteps[z]]
		}
		for t := 0; t < n; t++ {
			num[order[t]] += w[t]
		}
		for z := 0; z < dimension; z++ {
			hz := hazard[z]
			ms := mSteps[z]
			vr := math.Max(hz*B[ms]-hz*hz*C[ms], 0.0)
			out = append(out, num[z]/math.Sqrt(vr+varOffset))
		}
	}
	return out
}

func fastFullResidual(order []int32, hazard []float64) []float64 {
	return hazardResidual(order, hazard, 1e-12, resScales[:], 0.1, make([]float64, 0, 355*3))
}

func extractSiblingOpen(arr []int32, hazard []float64) []float64 {
	Lp := min(len(arr), 360)
	sub := arr[:Lp]
	z0 := make([]int, Lp)
	b64 := make([]int, Lp)
	dec := make([]int, Lp)
	m10 := make([]int, Lp)
	for t := 0; t < Lp; t++ {
		v := int(sub[t])
		z := v - 1
		z0[t] = z
		b64[t] = (z * 64) / dimension
		dec[t] = v / 10
		m10[t] = v % 10
	}

	out := make([]float64, 0, 2105)
	for _, tau := range []float64{3.0, 10.0, 35.0} {
		w := make([]float64, Lp)
		wSum := 0.0
		for t := 0; t < Lp; t++ {
			wt := math.Exp(-float64(t) / tau)
			w[t] = wt
			wSum += wt
		}
		cTok := make([]float64, dimension)
		cB64 := make([]float64, 64)
		cDec := make([]float64, 36)
		cM10 := make([]float64, 10)
		for t := 0; t < Lp; t++ {
			wn := w[t] / wSum
			cTok[z0[t]] += wn
			cB64[b64[t]] += wn
			cDec[dec[t]] += wn
			cM10[m10[t]] += wn
		}
		for _, v := range cTok {
			out = append(out, math.Sqrt(v+1e-4))
		}
		for _, v := range cB64 {
			out = append(out, math.Sqrt(v+1e-3))
		}
		for _, v := range cDec {
			out = append(out, math.Sqrt(v+1e-3))
		}
		for _, v := range cM10 {
			out = append(out, math.Sqrt(v+2e-3))
		}
	}
	return hazardResidual(distinctOrder(sub), hazard, 1e-12, []float64{4.5, 10.0}, 0.08, out)
}

type windowedCdfLex struct {
	cdf    []float64
	lex    []float64
	orders [][]int32
}

func extractWindowedCdfLexOrders(arr, orderFull []int32, marg99Full, hazard []float64) windowedCdfLex {
	full := func() windowedCdfLex {
		return windowedCdfLex{
			cdf:    fastExtractCdf225(orderFull, marg99Full, hazard),
			lex:    fastFullResidual(orderFull, hazard),
			orders: [][]int32{orderFull},
		}
	}
	if len(arr) <= 460 {
		return full()
	}
	nWin := max(2, int(math.Floor(float64(len(arr))/325.0+0.5)))
	var cdfs, lexs [][]float64
	var orders [][]int32
	for _, ch := range splitChunks(arr, nWin) {
		if len(ch) >= 50 {
			ordC := distinctOrder(ch)
			m99C := precomputeCdfMarg99(ch)
			cdfs = append(cdfs, fastExtractCdf225(ordC, m99C, hazard))
			lexs = append(lexs, fastFullResidual(ordC, hazard))
			orders = append(orders, ordC)
		}
	}
	if len(cdfs) == 0 {
		return full()
	}
	cdfAvg := make([]float64, 225)
	lexAvg := make([]float64, 1065)
	invK := 1.0 / float64(len(cdfs))
	for k := range cdfs {
		for j := 0; j < 225; j++ {
			cdfAvg[j] += cdfs[k][j] * invK
		}
		for j := 0; j < 1065; j++ {
			lexAvg[j] += lexs[k][j] * invK
		}
	}
	return windowedCdfLex{cdf: cdfAvg, lex: lexAvg, orders: orders}
}

func periodogram16(zcScaled []float64) []float64 {
	L := len(zcScaled)
	pwr := make([]float64, 16)
	pSum := 0.0
	for m := 0; m < 16; m++ {
		freq := (2.0 * math.Pi * float64(m+1)) / 34.0
		re, im := 0.0, 0.0
		for t := 0; t < L; t++ {
			ang := freq * float64(t)
			re += zcScaled[t] * math.Cos(ang)
			im += zcScaled[t] * math.Sin(ang)
		}
		pm := re*re + im*im
		pwr[m] = pm
		pSum += pm
	}
	den := pSum + 1e-9
	for m := range pwr {
		pwr[m] /= den
	}
	return pwr
}

func buildUniqueSortedCounts(rawIdx []int32) ([]int32, []float64) {
	if len(rawIdx) == 0 {
		return nil, nil
	}
	sorted := append([]int32(nil), rawIdx...)
	sort.Slice(sorted, func(a, b int) bool { return sorted[a] < sorted[b] })
	var idxOut []int32
	var cntOut []float64
	cur := sorted[0]
	count := 1
	for i := 1; i < len(sorted); i++ {
		if sorted[i] == cur {
			count++
		} else {
			idxOut = append(idxOut, cur)
			cntOut = append(cntOut, float64(count))
			cur = sorted[i]
			count = 1
		}
	}
	idxOut = append(idxOut, cur)
	cntOut = append(cntOut, float64(count))
	return idxOut, cntOut
}

func hellingerCounts(counts []float64, alpha float64) []float64 {
	n := len(counts)
	out := make([]float64, n)
	cSum := 0.0
	for i := 0; i < n; i++ {
		ci := counts[i] + alpha
		out[i] = ci
		cSum += ci
	}
	invSum := 1.0 / cSum
	for i := 0; i < n; i++ {
		out[i] = math.Sqrt(out[i] * invSum)
	}
	return out
}

func indepRes2(a, b []int, na, nb int) []float64 {
	n := len(a)
	out := make([]float64, na*nb)
	if n < 1 {
		return out
	}
	invN := 1.0 / float64(n)
	ca := make([]float64, na)
	cb := make([]float64, nb)
	obs := make([]float64, na*nb)
	for t := 0; t < n; t++ {
		ai, bi := a[t], b[t]
		ca[ai]++
		cb[bi]++
		obs[ai*nb+bi]++
	}
	invDenA := 1.0 / (float64(n) + 0.5*float64(na))
	invDenB := 1.0 / (float64(n) + 0.5*float64(nb))
	pa := make([]float64, na)
	pb := make([]float64, nb)
	for i := range pa {
		pa[i] = (ca[i] + 0.5) * invDenA
	}
	for j := range pb {
		pb[j] = (cb[j] + 0.5) * invDenB
	}
	for i := 0; i < na; i++ {
		rowOff := i * nb
		for j := 0; j < nb; j++ {
			idx := rowOff + j
			ob := obs[idx] * invN
			ex := pa[i] * pb[j]
			out[idx] = (ob - ex) / math.Sqrt(ex*invN+1e-3)
		}
	}
	return out
}
