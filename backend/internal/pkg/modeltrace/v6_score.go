package modeltrace

// v6 multi-view scoring engine and selective (accept/reject) decision.
// Port of scoreV6PortablePacket and helpers in static/fingerprint-core.js.

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

func evalPsiSplineScalar(sp *psiSpline, x float64) float64 {
	y, dy, xMax := sp.Y, sp.Dy, sp.XMax
	n := len(y)
	if x >= xMax {
		return y[n-1] + dy[n-1]*(x-xMax)
	}
	xi := math.Max(x, 0)
	h := xMax / float64(n-1)
	pos := xi / h
	k := min(int(math.Floor(pos)), n-2)
	t := pos - float64(k)
	t2 := t * t
	t3 := t2 * t
	return (2.0*t3-3.0*t2+1.0)*y[k] +
		(t3-2.0*t2+t)*h*dy[k] +
		(-2.0*t3+3.0*t2)*y[k+1] +
		(t3-t2)*h*dy[k+1]
}

func evalPsiSplineVec(sp *psiSpline, xs []float64) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = evalPsiSplineScalar(sp, x)
	}
	return out
}

func cauchyRadialRow(raw []float64, radius float64) []float64 {
	rSafe := math.Max(radius, 1e-6)
	P := len(raw)
	u := make([]float64, P)
	sq := 0.0
	for i, v := range raw {
		u[i] = v / rSafe
		sq += u[i] * u[i]
	}
	scale := 1.35 / math.Sqrt(1.0+0.65*(sq/float64(P)))
	for i := range u {
		u[i] *= scale
	}
	return u
}

func standardizeRow(x, mu, sc []float64) []float64 {
	z := make([]float64, len(mu))
	for j := range z {
		z[j] = (x[j] - mu[j]) / sc[j]
	}
	return z
}

type pvResult struct{ m, c []float64 }

func scorePvOnePacket(pv *pvPacket, rowsX [][]float64) pvResult {
	K := len(rowsX)
	P := len(pv.B1)
	t1Rows := make([][]float64, K)
	t3Rows := make([][]float64, K)
	for k, x := range rowsX {
		z := standardizeRow(x, pv.Mu0, pv.Sc)
		if pv.DampC > 0.0 {
			proj := pv.DampC * dotArr(z, pv.UCot)
			for j := range z {
				z[j] -= proj * pv.UCot[j]
			}
		}
		h1 := pv.Q1.mulVec(z)
		raw1 := pv.W1.mulVec(h1)
		for p := 0; p < P; p++ {
			raw1[p] += pv.B1[p]
		}
		h3 := h1
		if pv.Q1 != pv.Q3 {
			h3 = pv.Q3.mulVec(z)
		}
		raw3 := pv.W3.mulVec(h3)
		for p := 0; p < P; p++ {
			raw3[p] += pv.B3[p]
		}
		t1Rows[k] = cauchyRadialRow(raw1, pv.R1)
		t3Rows[k] = cauchyRadialRow(raw3, pv.R3)
	}
	mOut := make([]float64, P)
	cOut := make([]float64, P)
	switch K {
	case 1:
		for p := 0; p < P; p++ {
			tb := 0.72*t1Rows[0][p] + 0.28*t3Rows[0][p]
			mOut[p] = tb
			cOut[p] = math.Tanh(tb)
		}
		return pvResult{mOut, cOut}
	case 2:
		for p := 0; p < P; p++ {
			tb0 := 0.50*t1Rows[0][p] + 0.50*t3Rows[0][p]
			tb1 := 0.50*t1Rows[1][p] + 0.50*t3Rows[1][p]
			mOut[p] = 0.5 * (tb0 + tb1)
			th0, th1 := math.Tanh(tb0), math.Tanh(tb1)
			mTh := 0.5 * (th0 + th1)
			vTh := 0.5 * ((th0-mTh)*(th0-mTh) + (th1-mTh)*(th1-mTh))
			cOut[p] = mTh * math.Max(0.25, 1.0-0.60*vTh)
		}
		return pvResult{mOut, cOut}
	}
	colBuf := make([]float64, K)
	thBuf := make([]float64, K)
	for p := 0; p < P; p++ {
		sumTb, sumTh := 0.0, 0.0
		for k := 0; k < K; k++ {
			tb := 0.30*t1Rows[k][p] + 0.70*t3Rows[k][p]
			colBuf[k] = tb
			sumTb += tb
			th := math.Tanh(tb)
			thBuf[k] = th
			sumTh += th
		}
		sort.Float64s(colBuf)
		mid := K >> 1
		med := colBuf[mid]
		if K&1 == 0 {
			med = 0.5 * (colBuf[mid-1] + colBuf[mid])
		}
		mOut[p] = 0.65*(sumTb/float64(K)) + 0.35*med
		mTh := sumTh / float64(K)
		vTh := 0.0
		for k := 0; k < K; k++ {
			vTh += (thBuf[k] - mTh) * (thBuf[k] - mTh)
		}
		vTh /= float64(K)
		cOut[p] = mTh * math.Max(0.25, 1.0-0.85*vTh)
	}
	return pvResult{mOut, cOut}
}

type vmfResult struct{ coh, ring, centAll, centSelf []float64 }

func scoreVmfOnePacket(vm *vmfPacket, rowsX [][]float64) vmfResult {
	K := len(rowsX)
	Kf := float64(K)
	r := vm.R
	M := len(vm.KappaC)
	Mf := float64(M)
	sp := vm.spline
	kapC := vm.KappaC
	medKc := medianSortedCopy(kapC)
	kapU0 := make([]float64, M)
	rhoRing := make([]float64, M)
	for c := 0; c < M; c++ {
		kapU0[c] = math.Min(kapC[c], medKc*1.25)
		rhoRing[c] = math.Min(vm.RhoSib[c], 0.52*vm.RhoC[c])
	}
	pb0 := evalPsiSplineVec(sp, vm.RhoC)
	ps0 := evalPsiSplineVec(sp, vm.RhoSib)
	pr0 := evalPsiSplineVec(sp, rhoRing)
	logNormC := evalPsiSplineVec(sp, kapC)
	logNormU0 := evalPsiSplineVec(sp, kapU0)

	Su := make([]float64, r)
	zbar := make([]float64, r)
	for _, x := range rowsX {
		z := standardizeRow(x, vm.Mu0, vm.Sc)
		zw := vm.PProj.mulVec(z)
		for j := 0; j < r; j++ {
			zw[j] -= vm.OffsetSub[j]
		}
		nrm := math.Max(normArr(zw), 1e-12)
		for j := 0; j < r; j++ {
			Su[j] += zw[j] / nrm
			zbar[j] += zw[j] / Kf
		}
	}
	suNorm := normArr(Su)

	llNoNorm := make([]float64, M)
	llc := make([]float64, M)
	lls := make([]float64, M)
	llu0 := make([]float64, M)
	normRing := make([]float64, M)
	for c := 0; c < M; c++ {
		muOff := c * r
		kc, rc, rs, rr := kapC[c], vm.RhoC[c], vm.RhoSib[c], rhoRing[c]
		var nb2, ns2, nr2 float64
		for j := 0; j < r; j++ {
			mJ := vm.MUnitBase[muOff+j]
			uq := kc * Su[j]
			vb := mJ*rc + uq
			vs := mJ*rs + uq
			vr := mJ*rr + uq
			nb2 += vb * vb
			ns2 += vs * vs
			nr2 += vr * vr
		}
		lnn := evalPsiSplineScalar(sp, math.Sqrt(nb2)) - pb0[c]
		llNoNorm[c] = lnn
		llc[c] = -Kf*logNormC[c] + lnn
		lls[c] = -Kf*logNormC[c] + evalPsiSplineScalar(sp, math.Sqrt(ns2)) - ps0[c]
		llu0[c] = -Kf*logNormU0[c] + evalPsiSplineScalar(sp, suNorm*kapU0[c])
		normRing[c] = math.Sqrt(nr2)
	}
	llu := logaddexp(
		math.Log(uUniformWeight/Mf)+logsumexp1d(llu0),
		math.Log(uSiblingWeight/Mf)+logsumexp1d(lls),
	)
	coh := make([]float64, M)
	ring := make([]float64, M)
	for c := 0; c < M; c++ {
		coh[c] = llc[c] - llu
		llUnifR := evalPsiSplineScalar(sp, suNorm*kapC[c])
		llHaloR := evalPsiSplineScalar(sp, normRing[c]) - pr0[c]
		ring[c] = llNoNorm[c] - logaddexp(math.Log(0.28)+llUnifR, math.Log(0.72)+llHaloR)
	}

	zbNorm := math.Max(normArr(zbar), 1e-12)
	ubar := make([]float64, r)
	for j := range ubar {
		ubar[j] = zbar[j] / zbNorm
	}
	est := &vm.OpenEst
	var kapO, lnO, khO, lnhO []float64
	switch {
	case K >= 3:
		kapO, lnO, khO, lnhO = est.Kap3, est.Ln3, est.Kh3, est.Lnh3
	case K == 2:
		kapO = make([]float64, M)
		khO = make([]float64, M)
		for c := 0; c < M; c++ {
			kapO[c] = 0.5 * (est.Kap1[c] + est.Kap3[c])
			khO[c] = 0.5 * (est.Kh1[c] + est.Kh3[c])
		}
		lnO = evalPsiSplineVec(sp, kapO)
		lnhO = evalPsiSplineVec(sp, khO)
	default:
		kapO, lnO, khO, lnhO = est.Kap1, est.Ln1, est.Kh1, est.Lnh1
	}
	llCO := make([]float64, M)
	llHO := make([]float64, M)
	for c := 0; c < M; c++ {
		muOff := c * r
		cosV := 0.0
		for j := 0; j < r; j++ {
			cosV += vm.MUnitBase[muOff+j] * ubar[j]
		}
		llCO[c] = kapO[c]*cosV - lnO[c]
		llHO[c] = khO[c]*cosV - lnhO[c]
	}
	aM := math.Log(0.30)
	llUMix := logaddexp(aM, math.Log(0.70/Mf)+logsumexp1d(llHO))
	centAll := make([]float64, M)
	centSelf := make([]float64, M)
	for c := 0; c < M; c++ {
		centAll[c] = llCO[c] - llUMix
		centSelf[c] = llCO[c] - logaddexp(aM, math.Log(0.70)+llHO[c])
	}
	return vmfResult{coh, ring, centAll, centSelf}
}

func scoreKrrOnePacket(kr *krrPacket, rowsX [][]float64, M int) []float64 {
	K := len(rowsX)
	nLm := kr.NLm
	dSub := kr.PKrr.rows
	out := make([]float64, M)
	lmN2 := make([]float64, nLm)
	for l := 0; l < nLm; l++ {
		row := kr.ZLm.data[l*dSub : (l+1)*dSub]
		lmN2[l] = dotArr(row, row)
	}
	kRbf := make([]float64, nLm)
	kLap := make([]float64, nLm)
	for _, x := range rowsX {
		z := standardizeRow(x, kr.Mu, kr.Sd)
		zq := kr.PKrr.mulVec(z)
		qN2 := dotArr(zq, zq)
		for l := 0; l < nLm; l++ {
			dotL := dotArr(zq, kr.ZLm.data[l*dSub:(l+1)*dSub])
			d2 := math.Max(qN2+lmN2[l]-2.0*dotL, 0.0)
			kRbf[l] = math.Exp(-d2 / kr.Bw)
			kLap[l] = math.Exp(-math.Sqrt(d2 / kr.Bw))
		}
		exRbf, exLap := 0.0, 0.0
		for i := 0; i < nLm; i++ {
			rOff := i * nLm
			hr, hl := 0.0, 0.0
			for j := 0; j < nLm; j++ {
				hr += kRbf[j] * kr.HRbf.data[rOff+j]
				hl += kLap[j] * kr.HLap.data[rOff+j]
			}
			exRbf += kRbf[i] * hr
			exLap += kLap[i] * hl
		}
		denRbf := math.Sqrt(math.Max(1.0-exRbf, 0.0) + 0.08)
		denLap := math.Sqrt(math.Max(1.0-exLap, 0.0) + 0.08)
		for c := 0; c < M; c++ {
			fRbf, fLap := 0.0, 0.0
			for l := 0; l < nLm; l++ {
				aOff := l*M + c
				fRbf += kRbf[l] * kr.AlphaRbf[aOff]
				fLap += kLap[l] * kr.AlphaLap[aOff]
			}
			out[c] += (0.45*(fRbf/denRbf) + 0.55*(fLap/denLap)) / float64(K)
		}
	}
	return out
}

// OperatingPoint holds the selective-classification acceptance thresholds.
type OperatingPoint struct {
	TauAbs   float64 `json:"tau_abs"`
	DomRival float64 `json:"dom_rival"`
	DomU     float64 `json:"dom_u"`
}

// Operating point presets from ModelTrace.
var OperatingPoints = map[string]OperatingPoint{
	"relaxed": {TauAbs: 0.40, DomRival: 1.80, DomU: 1.20},
	"default": {TauAbs: 0.46, DomRival: 1.65, DomU: 1.40},
	"strict":  {TauAbs: 0.60, DomRival: 3.50, DomU: 2.00},
}

// Reject reasons reported in Analysis.RejectReason.
const (
	RejectOutsideLibrary   = "outside_library_or_incompatible"
	RejectInsufficientGap  = "insufficient_margin_over_rival"
	RejectBelowProbability = "below_absolute_probability_floor"
)

type selectiveDecision struct {
	accepted                     bool
	predicted                    string
	rejectReason, rejectReasonZh string
	topCandidate                 string
	absoluteProbability          float64
	runnerUp                     string
	runnerUpProbability          float64
	unknownProbability           float64
	rivalRatio, unknownRatio     float64
	operatingPoint               string
	thresholds                   OperatingPoint
}

func evaluateSelectiveDecision(knownProbs []float64, pU float64, sources []string, opKey string) selectiveDecision {
	preset, ok := OperatingPoints[opKey]
	if !ok {
		opKey = "default"
		preset = OperatingPoints[opKey]
	}
	M := len(sources)
	topIdx := 0
	for i := 1; i < M; i++ {
		if knownProbs[i] > knownProbs[topIdx] {
			topIdx = i
		}
	}
	p1 := knownProbs[topIdx]
	p2 := 0.0
	runner := ""
	if M >= 2 {
		runnerIdx := -1
		for i := 0; i < M; i++ {
			if i != topIdx && (runnerIdx == -1 || knownProbs[i] > knownProbs[runnerIdx]) {
				runnerIdx = i
			}
		}
		p2 = knownProbs[runnerIdx]
		runner = sources[runnerIdx]
	}
	rivalRatio := p1 / math.Max(p2, 1e-12)
	uRatio := p1 / math.Max(pU, 1e-12)
	d := selectiveDecision{
		accepted:            true,
		predicted:           sources[topIdx],
		topCandidate:        sources[topIdx],
		absoluteProbability: p1,
		runnerUp:            runner,
		runnerUpProbability: p2,
		unknownProbability:  pU,
		rivalRatio:          rivalRatio,
		unknownRatio:        uRatio,
		operatingPoint:      opKey,
		thresholds:          preset,
	}
	if !(p1 >= preset.TauAbs && rivalRatio >= preset.DomRival && uRatio >= preset.DomU) {
		d.accepted = false
		d.predicted = ""
		switch {
		case uRatio < preset.DomU:
			d.rejectReason = RejectOutsideLibrary
			d.rejectReasonZh = fmt.Sprintf("未知/库外来源概率过高（P(U) = %.1f%%，Top-1 / U = %.2f× < %.1f×），疑似未收录型号或受强系统提示词干扰",
				pU*100, uRatio, preset.DomU)
		case rivalRatio < preset.DomRival:
			d.rejectReason = RejectInsufficientGap
			d.rejectReasonZh = fmt.Sprintf("候选近亲区分度不足（领先次优 %s 仅 %.2f× < %.1f×），建议提供完整 3 条挑战回答",
				runner, rivalRatio, preset.DomRival)
		default:
			d.rejectReason = RejectBelowProbability
			d.rejectReasonZh = fmt.Sprintf("最高候选绝对概率不足（P_abs = %.1f%% < %.0f%%）", p1*100, preset.TauAbs*100)
		}
	}
	return d
}

func takeCols(vec []float64, cols []int) []float64 {
	out := make([]float64, len(cols))
	for i, c := range cols {
		out[i] = vec[c]
	}
	return out
}

func sparseDot(ets []sparseVec, wMap map[int32]float64) float64 {
	s := 0.0
	for _, et := range ets {
		for i, idx := range et.idx {
			if wv, ok := wMap[idx]; ok {
				s += et.val[i] * wv
			}
		}
	}
	return s
}

type v6Output struct {
	knownProbs []float64
	pU         float64
	condProbs  []float64
	rawScores  []float64
	decision   selectiveDecision
}

func scoreV6PortablePacket(sequences [][]int32, d *portableBank, opKey string) v6Output {
	canon := make([][]int32, 0, len(sequences))
	for _, seq := range sequences {
		var kept []int32
		for _, v := range seq {
			if v >= valueMin && v <= valueMax {
				kept = append(kept, v)
			}
		}
		canon = append(canon, kept)
	}
	sort.SliceStable(canon, func(i, j int) bool { return slices.Compare(canon[i], canon[j]) < 0 })
	K := len(canon)
	Kf := float64(K)
	M := d.M

	var v1s, v2s, v3s, v4s, v5s, krrs, m14fs [][]float64
	var cdfs, cdfStables, lexs, dgs, fulls, vms, geoms, opens [][]float64
	var hg6s, taboos, grams [][]float64
	var ets []sparseVec
	nSb4 := len(d.SrefB4.Scalers)
	hasB5 := len(d.SrefB4.Pairs) > 0 && nSb4 == 5
	hasB6 := len(d.SrefB4.Pairs) > 0 && nSb4 == 6
	plSum := make([]float64, M)
	plPopSum := 0.0

	for _, arr := range canon {
		ordA := distinctOrder(arr)
		mf := extractModelFree(arr)
		fFreq := extractFreqAndReplag(arr)
		fGeom := extractGeometryFast(arr)
		marg99 := precomputeCdfMarg99(arr)
		f1497 := extractMarkov1497(arr)
		fChunk := extractChunk1065(arr)
		fAr := extractArFisher(arr, d.ArB0, d.ArA0, d.arMBase)
		w := extractWindowedCdfLexOrders(arr, ordA, marg99, d.Hazard)
		fc, fl := w.cdf, w.lex

		invOw := 1.0 / float64(len(w.orders))
		for _, ow := range w.orders {
			cls, pop := scorePlRankOnePortable(d.RvCoefs, M, d.RvShared, ow)
			for c := 0; c < M; c++ {
				plSum[c] += cls[c] * invOw
			}
			plPopSum += pop * invOw
		}

		v1s = append(v1s, fc[:195])
		v2s = append(v2s, concatF64(fl, fc[96:195], fFreq))
		v3s = append(v3s, fAr)
		v4s = append(v4s, concatF64(f1497, fChunk))
		v5s = append(v5s, concatF64(fc, mf.fDyn, fGeom, mf.fPl))
		krrs = append(krrs, concatF64(fAr[:1088], f1497, fc, fGeom))
		m14f := concatF64(f1497, fFreq)
		m14fs = append(m14fs, m14f)

		cdfs = append(cdfs, fc)
		cdfStables = append(cdfStables, takeCols(fc, stableCdfCols))
		lexs = append(lexs, fl)
		dgs = append(dgs, concatF64(mf.fDyn, fGeom))
		fulls = append(fulls, concatF64(fc, mf.fPl, mf.fh))
		vms = append(vms, concatF64(f1497, fChunk[355:]))
		geoms = append(geoms, fGeom)
		ets = append(ets, mf.fet)
		if hasB5 {
			opens = append(opens, extractSiblingOpen(arr, d.Hazard))
		}
		if hasB6 {
			hg6s = append(hg6s, concatF64(mf.fh, fGeom))
			taboos = append(taboos, extractTabooFast(arr))
			grams = append(grams, extractSeqGrammar(arr))
		}
	}

	plGain := make([]float64, M)
	for c := range plGain {
		plGain[c] = plSum[c] - plPopSum
	}
	nPairs := M * (M - 1) / 2
	pFirst := make([]int, 0, nPairs)
	pSecond := make([]int, 0, nPairs)
	for a := 0; a < M; a++ {
		for b := a + 1; b < M; b++ {
			pFirst = append(pFirst, a)
			pSecond = append(pSecond, b)
		}
	}

	pv1 := scorePvOnePacket(&d.Pvs[0], v1s)
	pv2 := scorePvOnePacket(&d.Pvs[1], v2s)
	pv3 := scorePvOnePacket(&d.Pvs[2], v3s)
	pv4 := scorePvOnePacket(&d.Pvs[3], v4s)
	pv5 := scorePvOnePacket(&d.Pvs[4], v5s)

	krS := scoreKrrOnePacket(&d.KrMm, krrs, M)
	medKr := medianSortedCopy(krS)
	stdKr := math.Max(stdArr(krS), 0.12)
	krZ := make([]float64, M)
	for c := range krZ {
		krZ[c] = (krS[c] - medKr) / stdKr
	}

	vInputs := [6][][]float64{v3s, cdfStables, dgs, fulls, lexs, vms}
	cohTot := make([]float64, M)
	rngTot := make([]float64, M)
	centAll := make([]float64, M)
	centSelf := make([]float64, M)
	for ch := 0; ch < 6; ch++ {
		wV := vmfWeights6[ch]
		vr := scoreVmfOnePacket(&d.Vmfs[ch], vInputs[ch])
		for c := 0; c < M; c++ {
			cohTot[c] += wV * vr.coh[c]
			rngTot[c] += wV * vr.ring[c]
			centAll[c] += wV * vr.centAll[c]
			centSelf[c] += wV * vr.centSelf[c]
		}
	}

	b4Covered := map[[2]int]bool{}
	for _, pm := range d.SrefB4.Pairs {
		b4Covered[[2]int{pm.A, pm.B}] = true
	}
	rVmf0 := make([]float64, M)
	rVmf := make([]float64, M)
	for c := 0; c < M; c++ {
		rVmf0[c] = gammaCondVMF * cohTot[c]
		rVmf[c] = rVmf0[c]
	}

	if len(d.RefEt.Pairs) > 0 {
		lseR := logsumexp1d(rVmf0)
		q0 := make([]float64, M)
		for c := range q0 {
			q0[c] = math.Exp(rVmf0[c] - lseR)
		}
		zc := make([]float64, 225)
		for j := 0; j < 225; j++ {
			s := 0.0
			for k := 0; k < K; k++ {
				s += (cdfs[k][j] - d.RefEt.MuC[j]) / d.RefEt.ScC[j]
			}
			zc[j] = s / Kf
		}
		gDim := len(d.RefEt.MuG)
		zg := make([]float64, gDim)
		for j := 0; j < gDim; j++ {
			s := 0.0
			for k := 0; k < K; k++ {
				s += (geoms[k][j] - d.RefEt.MuG[j]) / d.RefEt.ScG[j]
			}
			zg[j] = s / Kf
		}
		zSub := takeCols(zc, subliminalCols)
		zMg := concatF64(takeCols(zc, macroCols), zg)
		adj := make([]float64, M)
		for i := range d.RefEt.Pairs {
			pm := &d.RefEt.Pairs[i]
			a, b := pm.A, pm.B
			if b4Covered[[2]int{a, b}] || q0[a]+q0[b] < 0.01 {
				continue
			}
			etSum := 0.0
			if len(pm.wMap) > 0 {
				etSum = sparseDot(ets, pm.wMap)
			}
			etSc := etSum/Kf - pm.Emid
			dot1 := 0.0
			for j := range zSub {
				dot1 += (zSub[j] - pm.M1[j]) * pm.W1[j]
			}
			s1 := 0.55*dot1 + 0.45*etSc
			s2 := 0.0
			for j := range zMg {
				s2 += (zMg[j] - pm.M2[j]) * pm.W2[j]
			}
			v0 := pm.Var2[0] / Kf
			v1 := pm.Var2[1] / Kf
			lla := -0.5 * ((s1-pm.MuA[0])*(s1-pm.MuA[0])/v0 + (s2-pm.MuA[1])*(s2-pm.MuA[1])/v1)
			llb := -0.5 * ((s1-pm.MuB[0])*(s1-pm.MuB[0])/v0 + (s2-pm.MuB[1])*(s2-pm.MuB[1])/v1)
			lamAb := math.Min(siblingClip, math.Max(-siblingClip, alphaSibling*pm.Rel*(lla-llb)))
			adj[a] += q0[b] * lamAb
			adj[b] -= q0[a] * lamAb
		}
		for c := 0; c < M; c++ {
			rVmf[c] = rVmf0[c] + adj[c]
		}
	}

	b4PairMat := make([]float64, M*M)
	if len(d.SrefB4.Pairs) > 0 {
		kGain := Kf / (1.0 + (Kf-1)*0.12)
		sub := func(rows [][]float64, lo, hi int) [][]float64 {
			out := make([][]float64, len(rows))
			for i, r := range rows {
				if hi < 0 {
					out[i] = r[lo:]
				} else {
					out[i] = r[lo:hi]
				}
			}
			return out
		}
		var rawBlocks [][][]float64
		switch {
		case hasB6 && len(d.SrefB4.Scalers[0].Mu) == 96:
			rawBlocks = [][][]float64{sub(cdfs, 0, 96), cdfStables, sub(m14fs, 355, 1497), m14fs, taboos, grams}
		case hasB6:
			rawBlocks = [][][]float64{cdfs, hg6s, m14fs, lexs, taboos, grams}
		case nSb4 == 4 && len(d.SrefB4.Scalers[0].Mu) == 96:
			rawBlocks = [][][]float64{sub(cdfs, 0, 96), cdfStables, sub(m14fs, 355, 1497), m14fs}
		case hasB5:
			joined := make([][]float64, len(m14fs))
			for i, mfv := range m14fs {
				joined[i] = concatF64(mfv[:355], mfv[1497:])
			}
			rawBlocks = [][][]float64{sub(cdfs, 0, 96), cdfs, joined, lexs, opens}
		default:
			rawBlocks = [][][]float64{cdfs, dgs, m14fs, lexs}
		}
		zBars := make([][]float64, len(rawBlocks))
		for bi, blkRows := range rawBlocks {
			s := &d.SrefB4.Scalers[bi]
			Db := len(s.Mu)
			zbMean := make([]float64, Db)
			projs := make([]float64, s.rc)
			for k := 0; k < K; k++ {
				z := standardizeRow(blkRows[k], s.Mu, s.Sc)
				if s.rc > 0 {
					for r := 0; r < s.rc; r++ {
						projs[r] = s.dmp[r] * dotArr(z, s.uc[r*Db:(r+1)*Db])
					}
					for r := 0; r < s.rc; r++ {
						p := projs[r]
						off := r * Db
						for j := 0; j < Db; j++ {
							z[j] -= p * s.uc[off+j]
						}
					}
				}
				for j := 0; j < Db; j++ {
					zbMean[j] += z[j] / Kf
				}
			}
			zBars[bi] = zbMean
		}
		for i := range d.SrefB4.Pairs {
			pm := &d.SrefB4.Pairs[i]
			etSc := 0.0
			if len(pm.wMap) > 0 {
				etSc = sparseDot(ets, pm.wMap)/Kf - pm.EmidS
			}
			tot1 := etSc + pm.Bias
			for bi := range rawBlocks {
				zb, mid, w := zBars[bi], pm.Mids[bi], pm.Ws[bi]
				for j := range zb {
					tot1 += (zb[j] - mid[j]) * w[j]
				}
			}
			llrK := math.Min(9.5, math.Max(-9.5, pm.Rel*kGain*tot1))
			b4PairMat[pm.A*M+pm.B] = llrK
			b4PairMat[pm.B*M+pm.A] = -llrK
		}
	}

	var thUse []float64
	var tauUse float64
	switch {
	case K >= 3:
		thUse, tauUse = d.Theta3, d.Tau3
	case K == 2:
		thUse = make([]float64, 13)
		for j := range thUse {
			thUse[j] = 0.45*d.Theta1[j] + 0.55*d.Theta3[j]
		}
		tauUse = d.tau2
	default:
		thUse, tauUse = d.Theta1, d.Tau1
	}

	LMat := make([]float64, M*M)
	for p := 0; p < nPairs; p++ {
		a, b := pFirst[p], pSecond[p]
		logit := pv1.m[p]*thUse[0] + pv1.c[p]*thUse[1] +
			pv2.m[p]*thUse[2] + pv2.c[p]*thUse[3] +
			pv3.m[p]*thUse[4] + pv3.c[p]*thUse[5] +
			pv4.m[p]*thUse[6] + pv4.c[p]*thUse[7] +
			pv5.m[p]*thUse[8] + pv5.c[p]*thUse[9] +
			(plGain[a]-plGain[b])*thUse[10] +
			(rVmf[a]-rVmf[b])*thUse[11] +
			(krZ[a]-krZ[b])*thUse[12]
		LMat[a*M+b] = logit
		LMat[b*M+a] = -logit
	}
	debiased := func(a, b int) float64 {
		p := a*M - (a*(a+1))/2 + (b - a - 1)
		return pv1.m[p]*thUse[0] + pv1.c[p]*thUse[1] +
			pv4.m[p]*thUse[6] + pv4.c[p]*thUse[7] +
			(plGain[a]-plGain[b])*thUse[10] +
			(rVmf[a]-rVmf[b])*thUse[11]
	}
	for i := range d.SrefB4.Pairs {
		pm := &d.SrefB4.Pairs[i]
		a, b := pm.A, pm.B
		if pm.Rel >= 0.70 {
			var lDeb float64
			if a < b {
				lDeb = debiased(a, b)
			} else {
				lDeb = -debiased(b, a)
			}
			loAb := 0.25*lDeb + 1.20*b4PairMat[a*M+b]
			LMat[a*M+b] = loAb
			LMat[b*M+a] = -loAb
		} else {
			sib := 1.00 * b4PairMat[a*M+b]
			LMat[a*M+b] += sib
			LMat[b*M+a] -= sib
		}
	}

	scaledCond := make([]float64, M)
	negRow := make([]float64, M)
	for a := 0; a < M; a++ {
		for b := 0; b < M; b++ {
			negRow[b] = -LMat[a*M+b]
		}
		scaledCond[a] = tauUse * (-logsumexp1d(negRow))
	}
	lseCond := logsumexp1d(scaledCond)
	logQCond := make([]float64, M)
	topIdx := 0
	for c := 0; c < M; c++ {
		logQCond[c] = scaledCond[c] - lseCond
		if scaledCond[c] > scaledCond[topIdx] {
			topIdx = c
		}
	}

	const piUnknown = 0.5
	logPriorOdds := math.Log((1.0 - piUnknown) / piUnknown)
	nTop := d.Vmfs[3].EffN[topIdx]
	sizeScale := nTop / (nTop + 4.5)
	Mf := float64(M)
	lbfCoh := math.Max(0.76*(logsumexp1d(cohTot)-math.Log(Mf)), -3.60)
	var tauRing, wKrr, krrFlr, centThr float64
	switch {
	case K >= 3:
		tauRing, wKrr, krrFlr, centThr = 1.06*sizeScale, 2.20, 0.12, 1.48*sizeScale
	case K == 2:
		tauRing, wKrr, krrFlr, centThr = 0.75*sizeScale, 1.75, 0.11, 1.01*sizeScale
	default:
		tauRing, wKrr, krrFlr, centThr = 0.44*sizeScale, 1.30, 0.10, 0.54*sizeScale
	}
	lbfRing := 0.85*(rngTot[topIdx]-tauRing) + wKrr*(krS[topIdx]-krrFlr)
	centLse := logsumexp1d(centAll) - math.Log(Mf)
	lbfCent := 0.45 * (0.45*centLse + 0.55*centSelf[topIdx] - centThr)
	lbfKnown := 0.44*lbfCoh + 0.44*lbfRing + 0.12*lbfCent + logPriorOdds

	logPU := -logaddexp0(lbfKnown)
	logPKnown := -logaddexp0(-lbfKnown)
	jointLp := make([]float64, M+1)
	for c := 0; c < M; c++ {
		jointLp[c] = logPKnown + logQCond[c]
	}
	jointLp[M] = logPU
	lseJoint := logsumexp1d(jointLp)
	probs := make([]float64, M+1)
	probSum := 0.0
	for i := range probs {
		probs[i] = math.Exp(jointLp[i] - lseJoint)
		probSum += probs[i]
	}
	for i := range probs {
		probs[i] /= probSum
	}
	knownProbs := probs[:M]
	pU := probs[M]
	condProbs := make([]float64, M)
	condSum := 0.0
	for c := range condProbs {
		condProbs[c] = math.Exp(logQCond[c])
		condSum += condProbs[c]
	}
	for c := range condProbs {
		condProbs[c] /= condSum
	}
	return v6Output{
		knownProbs: knownProbs,
		pU:         pU,
		condProbs:  condProbs,
		rawScores:  scaledCond,
		decision:   evaluateSelectiveDecision(knownProbs, pU, d.PresentSources, opKey),
	}
}
