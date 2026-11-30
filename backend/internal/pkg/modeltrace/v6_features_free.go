package modeltrace

// Model-free / frequency feature extractors of the ModelTrace v6 engine.
// Line-by-line port of static/fingerprint-core.js.

import "math"

type modelFreeFeatures struct {
	fh   []float64
	fPl  []float64
	fDyn []float64
	fet  sparseVec
}

func int32sToF64(v []int32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return out
}

func extractModelFree(arr []int32) modelFreeFeatures {
	L := len(arr)
	Lf := float64(L)
	z0 := make([]int32, L)
	cnt := make([]float64, dimension)
	for i := 0; i < L; i++ {
		z := arr[i] - 1
		z0[i] = z
		cnt[z]++
	}

	entTok := 0.0
	for z := 0; z < dimension; z++ {
		if cnt[z] > 0 {
			p := cnt[z] / Lf
			entTok -= p * math.Log(p)
		}
	}
	entTok /= math.Log(dimension)

	b16 := make([]int, L)
	h16Cnt := make([]float64, 16)
	m10Cnt := make([]float64, 10)
	tenCnt := make([]float64, 10)
	hunCnt := make([]float64, 4)
	for i := 0; i < L; i++ {
		v := int(arr[i])
		sb := min(int(z0[i])*16/dimension, 15)
		b16[i] = sb
		h16Cnt[sb]++
		m10Cnt[v%10]++
		tenCnt[(v/10)%10]++
		hunCnt[v/100]++
	}
	h16 := make([]float64, 16)
	for i := range h16 {
		h16[i] = math.Sqrt((h16Cnt[i] + 0.10) / (Lf + 1.6))
	}
	hMod10 := make([]float64, 10)
	hTens := make([]float64, 10)
	for i := 0; i < 10; i++ {
		hMod10[i] = math.Sqrt((m10Cnt[i] + 0.10) / (Lf + 1.0))
		hTens[i] = math.Sqrt((tenCnt[i] + 0.10) / (Lf + 1.0))
	}
	hHund := make([]float64, 4)
	for i := range hHund {
		hHund[i] = math.Sqrt((hunCnt[i] + 0.10) / (Lf + 0.4))
	}

	segEdges := []int{0, L / 4, (2 * L) / 4, (3 * L) / 4, L}
	segH16 := make([][]float64, 0, 4)
	segMeans := make([]float64, 4)
	segStds := make([]float64, 4)
	for s := 0; s < 4; s++ {
		sub := z0[segEdges[s]:segEdges[s+1]]
		if len(sub) > 0 {
			sc := make([]float64, 16)
			for _, z := range sub {
				sc[min(int(z)*16/dimension, 15)]++
			}
			sh := make([]float64, 16)
			for b := range sh {
				sh[b] = math.Sqrt((sc[b] + 0.10) / (float64(len(sub)) + 1.6))
			}
			segH16 = append(segH16, sh)
			subF := int32sToF64(sub)
			segMeans[s] = meanArr(subF) / dimension
			segStds[s] = stdArr(subF) / dimension
		} else {
			segH16 = append(segH16, filled(16, 0.25))
			segMeans[s] = 0.5
			segStds[s] = 0.28
		}
	}

	nDiff := max(L-1, 0)
	diffs := make([]float64, nDiff)
	adiffs := make([]float64, nDiff)
	adiffsScaled := make([]float64, nDiff)
	var negCnt, zeroCnt, posCnt int
	for i := 0; i < nDiff; i++ {
		df := float64(arr[i+1] - arr[i])
		diffs[i] = df
		ad := math.Abs(df)
		adiffs[i] = ad
		adiffsScaled[i] = ad / dimension
		switch {
		case df < 0:
			negCnt++
		case df == 0:
			zeroCnt++
		default:
			posCnt++
		}
	}
	nStep := float64(max(nDiff, 1))
	stepSigns := []float64{float64(negCnt) / nStep, float64(zeroCnt) / nStep, float64(posCnt) / nStep}
	dQuant := make([]float64, 6)
	if nDiff > 0 {
		dQuant = quantileLinear(adiffsScaled, []float64{0.1, 0.25, 0.5, 0.75, 0.9, 0.98})
	}
	smallSteps := make([]float64, 0, 7)
	for _, k := range []float64{1, 2, 3, 5, 10, 20, 50} {
		if nDiff == 0 {
			smallSteps = append(smallSteps, 0.0)
			continue
		}
		c := 0
		for _, ad := range adiffs {
			if ad <= k {
				c++
			}
		}
		smallSteps = append(smallSteps, float64(c)/float64(nDiff))
	}

	markov8 := make([]float64, 64)
	for i := 0; i < L-1; i++ {
		bu := min(int(z0[i])*8/dimension, 7)
		bv := min(int(z0[i+1])*8/dimension, 7)
		markov8[bu*8+bv]++
	}
	for i := range markov8 {
		markov8[i] = math.Sqrt((markov8[i] + 0.10) / (nStep + 6.4))
	}

	mod10Tr := make([]float64, 100)
	for i := 0; i < L-1; i++ {
		mod10Tr[int(arr[i]%10)*10+int(arr[i+1]%10)]++
	}
	for i := range mod10Tr {
		mod10Tr[i] = math.Sqrt((mod10Tr[i] + 0.05) / (nStep + 5.0))
	}

	arrF := int32sToF64(arr)
	meanA := meanArr(arrF)
	zc := make([]float64, L)
	zcScaled := make([]float64, L)
	zcDenom := 1e-9
	for i := 0; i < L; i++ {
		v := arrF[i] - meanA
		zc[i] = v
		zcScaled[i] = v / dimension
		zcDenom += v * v
	}
	acf := make([]float64, 8)
	for lag := 1; lag <= 8; lag++ {
		if L > lag {
			s := 0.0
			for i := 0; i < L-lag; i++ {
				s += zc[i] * zc[i+lag]
			}
			acf[lag-1] = s / zcDenom
		}
	}

	seen := map[int32]int{}
	var repLags []int
	firstDupPos := 1.0
	foundDup := false
	for i := 0; i < L; i++ {
		val := arr[i]
		if prev, ok := seen[val]; ok {
			if !foundDup {
				firstDupPos = float64(i) / Lf
				foundDup = true
			}
			repLags = append(repLags, i-prev)
		}
		seen[val] = i
	}
	nUniq := float64(len(seen))
	uniqRatio := nUniq / Lf
	expectedUniq := dimension * (1.0 - math.Pow((dimension-1.0)/dimension, Lf))
	couponExcess := (nUniq - expectedUniq) / math.Max(math.Sqrt(Lf), 1.0)
	lagHist := make([]float64, len(lagBinsEdge)+1)
	if len(repLags) > 0 {
		for _, lg := range repLags {
			bi := 0
			for _, e := range lagBinsEdge {
				if lg >= e {
					bi++
				} else {
					break
				}
			}
			lagHist[bi]++
		}
		for b := range lagHist {
			lagHist[b] /= float64(len(repLags))
		}
	}

	uVals := make([]float64, L)
	for i := 0; i < L; i++ {
		uVals[i] = (arrF[i] - 0.5) / dimension
	}
	uGrid := make([]float64, 19)
	for i := range uGrid {
		uGrid[i] = 0.05 * float64(i+1)
	}
	empCdfQ := quantileLinear(uVals, uGrid)
	empCdf := make([]float64, 19)
	for i := range empCdf {
		empCdf[i] = empCdfQ[i] - uGrid[i]
	}

	specBins := periodogram16(zcScaled)
	turnRate := 0.5
	if len(diffs) >= 2 {
		tc := 0
		for i := 0; i < len(diffs)-1; i++ {
			if diffs[i]*diffs[i+1] < 0 {
				tc++
			}
		}
		turnRate = float64(tc) / float64(len(diffs)-1)
	}

	fh := concatF64(
		h16, hMod10, hTens, hHund, segH16[0], segH16[1], segMeans, segStds,
		stepSigns, dQuant, smallSteps, markov8, acf,
		[]float64{math.Log(Lf / 200.0), Lf / 400.0, uniqRatio, couponExcess, entTok, firstDupPos, float64(len(repLags)) / Lf, turnRate},
		lagHist, empCdf, specBins,
	)

	order := distinctOrder(arr)
	m := len(order)
	mf := float64(m)
	fPl := make([]float64, dimension+28)
	pos := make([]float64, m)
	orderF := make([]float64, m)
	for i := 0; i < m; i++ {
		pos[i] = float64(i)
		orderF[i] = float64(order[i])
		fPl[order[i]] = (1.0 - float64(i)/math.Max(mf, 1)) - (0.5 * mf / dimension)
	}
	diffAbsSum := 0.0
	var diffP1, diffM1, diffLe5 int
	for i := 0; i < m-1; i++ {
		df := int(order[i+1] - order[i])
		ad := absInt(df)
		diffAbsSum += float64(ad)
		if df == 1 {
			diffP1++
		}
		if df == -1 {
			diffM1++
		}
		if ad <= 5 {
			diffLe5++
		}
	}
	cond := func(ok bool, v func() float64) float64 {
		if ok {
			return v()
		}
		return 0.0
	}
	plTail := []float64{
		mf / dimension,
		(dimension - mf) / dimension,
		math.Log((mf + 1.0) / 200.0),
		meanArr(orderF)/dimension - 0.5,
		stdArr(orderF) / dimension,
		orderF[0]/dimension - 0.5,
		orderF[m-1]/dimension - 0.5,
		meanArr(orderF[:min(10, m)])/dimension - 0.5,
		meanArr(orderF[:min(30, m)])/dimension - 0.5,
		meanArr(orderF[max(0, m-30):])/dimension - 0.5,
		cond(m >= 3, func() float64 { return corrcoef1d(pos, orderF) }),
		cond(m >= 2, func() float64 { return (diffAbsSum / (mf - 1)) / dimension }),
		cond(m >= 2, func() float64 { return float64(diffP1) / (mf - 1) }),
		cond(m >= 2, func() float64 { return float64(diffM1) / (mf - 1) }),
		cond(m >= 2, func() float64 { return float64(diffLe5) / (mf - 1) }),
		stat.hCum[m-1] / 6.5,
	}
	copy(fPl[dimension:], plTail)
	for q := 0; q < 12; q++ {
		loQ := (q * m) / 12
		hiQ := m
		if q < 11 {
			hiQ = ((q + 1) * m) / 12
		}
		subO := orderF[loQ:hiQ]
		if len(subO) > 0 {
			fPl[dimension+16+q] = meanArr(subO)/dimension - 0.5
		}
	}

	tr32 := make([]float64, 1024)
	for i := 0; i < L-1; i++ {
		bu := min(int(z0[i])*32/dimension, 31)
		bv := min(int(z0[i+1])*32/dimension, 31)
		tr32[bu*32+bv]++
	}
	tr32Sub := make([]float64, 256)
	for i := range tr32Sub {
		tr32Sub[i] = math.Sqrt((tr32[i*4] + 0.02) / (nStep + 1024*0.02))
	}
	tr16L2 := make([]float64, 256)
	for i := 0; i < L-2; i++ {
		tr16L2[b16[i]*16+b16[i+2]]++
	}
	tr16Sub := make([]float64, 128)
	denL2 := float64(max(L-2, 1)) + 256*0.05
	for i := range tr16Sub {
		tr16Sub[i] = math.Sqrt((tr16L2[i*2] + 0.05) / denL2)
	}
	cntSub := make([]float64, 23)
	for i := range cntSub {
		cntSub[i] = math.Sqrt((cnt[i*16] + 0.1) / (Lf + 35.5))
	}
	fDyn := concatF64(tr32Sub, tr16Sub, mod10Tr, segH16[2], segH16[3], cntSub)

	return modelFreeFeatures{fh: fh, fPl: fPl, fDyn: fDyn, fet: extractSparseSeqEvents(arr)}
}

func extractFreqAndReplag(arr []int32) []float64 {
	L := len(arr)
	Lf := float64(L)
	cAll := make([]float64, dimension)
	for _, v := range arr {
		cAll[v-1]++
	}
	hAll := make([]float64, dimension)
	for z := range hAll {
		hAll[z] = math.Sqrt((cAll[z] + 0.10) / (Lf + 0.10*dimension))
	}
	half := L / 2
	c1 := make([]float64, dimension)
	c2 := make([]float64, dimension)
	for i := 0; i < half; i++ {
		c1[arr[i]-1]++
	}
	for i := half; i < L; i++ {
		c2[arr[i]-1]++
	}
	h1 := make([]float64, dimension)
	h2 := make([]float64, dimension)
	d1 := float64(max(half, 1)) + 0.05*dimension
	d2 := float64(max(L-half, 1)) + 0.05*dimension
	diffSq := 0.0
	for z := 0; z < dimension; z++ {
		h1[z] = math.Sqrt((c1[z] + 0.05) / d1)
		h2[z] = math.Sqrt((c2[z] + 0.05) / d2)
		df := h1[z] - h2[z]
		diffSq += df * df
	}
	driftL2 := math.Sqrt(diffSq)
	driftCos := dotArr(h1, h2) / (normArr(h1)*normArr(h2) + 1e-12)

	multHist := make([]float64, 7)
	for z := 0; z < dimension; z++ {
		k := int(cAll[z])
		if k >= 6 {
			multHist[6]++
		} else {
			multHist[k]++
		}
	}
	for k := range multHist {
		multHist[k] /= dimension
	}

	lastPos := map[int32]int{}
	var lags []float64
	immRep := 0
	for i := 0; i < L; i++ {
		x := arr[i]
		if p, ok := lastPos[x]; ok {
			lg := i - p
			lags = append(lags, float64(lg))
			if lg <= 3 {
				immRep++
			}
		}
		lastPos[x] = i
	}
	denom := math.Max(Lf, 1)
	repRate := float64(len(lags)) / denom
	meanLag := 1.0
	qLag := []float64{1, 1, 1, 1, 1}
	if len(lags) > 0 {
		scaled := make([]float64, len(lags))
		for i, lg := range lags {
			scaled[i] = lg / Lf
		}
		meanLag = meanArr(scaled)
		qLag = quantileLinear(scaled, []float64{0.1, 0.25, 0.5, 0.75, 0.9})
	}
	out := make([]float64, 0, dimension+17)
	out = append(out, hAll...)
	out = append(out, multHist...)
	out = append(out, driftL2, driftCos, repRate, float64(immRep)/denom, meanLag)
	out = append(out, qLag...)
	return out
}
