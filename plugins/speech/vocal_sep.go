// Optional ONNX vocal separation (MDX-Net Kim_Vocal_2) for noisy or heavy-BGM
// audio before Whisper transcription.

package main

import (
	"encoding/binary"
	"math"
	"math/cmplx"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

const (
	vocalModelFile = "Kim_Vocal_2.onnx"
	vocalModelURL  = "https://github.com/TRvlvr/model_repo/releases/download/all_public_uvr_models/Kim_Vocal_2.onnx"

	vocalInRate    = 16000
	vocalModelRate = 44100
	mdxNFFT        = 7680 // 512 * 15
	mdxHop         = 1024
	mdxDimF        = 3072
	mdxDimT        = 256
	mdxChunkSize   = mdxHop * (mdxDimT - 1)
	mdxMargin      = mdxHop * 16
	mdxCompensate  = float32(1.009)
	mdxRadix512    = 512
	mdxRadix15     = 15
)

func resampleLinear(x []float32, srcRate, dstRate, dstLen int) []float32 {
	if len(x) == 0 {
		return x
	}
	nOut := dstLen
	if nOut <= 0 {
		nOut = max(1, int(math.Round(float64(len(x))*float64(dstRate)/float64(srcRate))))
	}
	if nOut == len(x) {
		out := make([]float32, len(x))
		copy(out, x)
		return out
	}
	out := make([]float32, nOut)
	if len(x) == 1 || nOut == 1 {
		for i := range out {
			out[i] = x[0]
		}
		return out
	}
	scale := float64(len(x)-1) / float64(nOut-1)
	for i := range nOut {
		pos := float64(i) * scale
		lo := int(pos)
		hi := min(lo+1, len(x)-1)
		frac := float32(pos - float64(lo))
		out[i] = x[lo]*(1-frac) + x[hi]*frac
	}
	return out
}

func hannWindow(n int) []float32 {
	w := make([]float32, n)
	for i := range n {
		w[i] = float32(0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(n))))
	}
	return w
}

// mdxFFT performs exact 7680-point FFT/IFFT using Cooley-Tukey decomposition
// 7680 = 15 * 512 (15-point DFT + 512-point radix-2 FFT).
type mdxFFT struct {
	twiddleFwd []complex128
	twiddleInv []complex128
	dft15Fwd   [mdxRadix15][mdxRadix15]complex128
	dft15Inv   [mdxRadix15][mdxRadix15]complex128
}

func newMDXFFT() *mdxFFT {
	f := &mdxFFT{
		twiddleFwd: make([]complex128, mdxNFFT),
		twiddleInv: make([]complex128, mdxNFFT),
	}
	for k := range mdxNFFT {
		ang := -2.0 * math.Pi * float64(k) / float64(mdxNFFT)
		f.twiddleFwd[k] = cmplx.Rect(1, ang)
		f.twiddleInv[k] = cmplx.Rect(1, -ang)
	}
	for r := range mdxRadix15 {
		for c := range mdxRadix15 {
			ang := -2.0 * math.Pi * float64(r*c) / float64(mdxRadix15)
			f.dft15Fwd[r][c] = cmplx.Rect(1, ang)
			f.dft15Inv[r][c] = cmplx.Rect(1, -ang)
		}
	}
	return f
}

func fft512InPlace(buf []complex128, inverse bool) {
	// Bit-reversal permutation.
	j := 0
	for i := 1; i < mdxRadix512; i++ {
		bit := mdxRadix512 >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	sign := -2.0 * math.Pi
	if inverse {
		sign = 2.0 * math.Pi
	}
	for length := 2; length <= mdxRadix512; length <<= 1 {
		half := length >> 1
		wLen := cmplx.Rect(1, sign/float64(length))
		for i := 0; i < mdxRadix512; i += length {
			w := complex(1, 0)
			for k := range half {
				u := buf[i+k]
				v := buf[i+k+half] * w
				buf[i+k] = u + v
				buf[i+k+half] = u - v
				w *= wLen
			}
		}
	}
}

func (f *mdxFFT) transform(in []complex128, out []complex128, inverse bool) {
	// Decompose N = N1 * N2 with N1 = 15, N2 = 512:
	// n = 15*n2 + n1, k = 512*k1 + k2
	var cols [mdxRadix15][mdxRadix512]complex128
	tw := f.twiddleFwd
	dft15 := &f.dft15Fwd
	if inverse {
		tw = f.twiddleInv
		dft15 = &f.dft15Inv
	}
	for n1 := range mdxRadix15 {
		row := cols[n1][:]
		for n2 := range mdxRadix512 {
			row[n2] = in[mdxRadix15*n2+n1]
		}
		fft512InPlace(row, inverse)
	}
	for k2 := range mdxRadix512 {
		var tmp [mdxRadix15]complex128
		for n1 := range mdxRadix15 {
			tmp[n1] = cols[n1][k2] * tw[(n1*k2)%mdxNFFT]
		}
		for k1 := range mdxRadix15 {
			var sum complex128
			for n1 := range mdxRadix15 {
				sum += tmp[n1] * dft15[k1][n1]
			}
			out[mdxRadix512*k1+k2] = sum
		}
	}
	if inverse {
		invN := 1.0 / float64(mdxNFFT)
		for i := range mdxNFFT {
			out[i] = complex(real(out[i])*invN, imag(out[i])*invN)
		}
	}
}

func reflectPad(src []float32, pad int) []float32 {
	n := len(src)
	out := make([]float32, n+2*pad)
	copy(out[pad:pad+n], src)
	for i := range pad {
		idx := pad - i
		if idx >= n {
			idx = n - 1
		}
		out[i] = src[idx]
		rIdx := n - 2 - i
		if rIdx < 0 {
			rIdx = 0
		}
		out[pad+n+i] = src[rIdx]
	}
	return out
}

func stftMDX(fft *mdxFFT, left, right, window []float32) []float32 {
	pad := mdxNFFT / 2
	sameChannel := len(left) == len(right) && len(left) > 0 && &left[0] == &right[0]
	padL := reflectPad(left, pad)
	var padR []float32
	if !sameChannel {
		padR = reflectPad(right, pad)
	}
	// Output shape: (1, 4, mdxDimF, mdxDimT)
	plane := mdxDimF * mdxDimT
	out := make([]float32, 4*plane)

	channels := [][]float32{padL}
	if !sameChannel {
		channels = append(channels, padR)
	}
	workers := min(max(runtime.NumCPU(), 1), 8)
	var wg sync.WaitGroup
	for ch, padded := range channels {
		reBase := (ch * 2) * plane
		imBase := (ch*2 + 1) * plane
		wg.Add(workers)
		for w := range workers {
			go func(wIdx int, src []float32, reOff, imOff int) {
				defer wg.Done()
				inBuf := make([]complex128, mdxNFFT)
				outBuf := make([]complex128, mdxNFFT)
				for t := wIdx; t < mdxDimT; t += workers {
					start := t * mdxHop
					for i := range mdxNFFT {
						inBuf[i] = complex(float64(src[start+i]*window[i]), 0)
					}
					fft.transform(inBuf, outBuf, false)
					for f := range mdxDimF {
						out[reOff+f*mdxDimT+t] = float32(real(outBuf[f]))
						out[imOff+f*mdxDimT+t] = float32(imag(outBuf[f]))
					}
				}
			}(w, padded, reBase, imBase)
		}
		wg.Wait()
	}
	if sameChannel {
		copy(out[2*plane:4*plane], out[0:2*plane])
	}
	return out
}

func istftMDX(fft *mdxFFT, spec []float32, window []float32) (left, right []float32) {
	pad := mdxNFFT / 2
	total := mdxChunkSize + 2*pad
	outL := make([]float32, total)
	outR := make([]float32, total)
	winSq := make([]float32, total)
	plane := mdxDimF * mdxDimT

	for t := range mdxDimT {
		start := t * mdxHop
		for i := range mdxNFFT {
			winSq[start+i] += window[i] * window[i]
		}
	}

	workers := min(max(runtime.NumCPU(), 1), 8)
	partL := make([][]float32, workers)
	partR := make([][]float32, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := range workers {
		partL[w] = make([]float32, total)
		partR[w] = make([]float32, total)
		go func(wIdx int) {
			defer wg.Done()
			inBuf := make([]complex128, mdxNFFT)
			outBuf := make([]complex128, mdxNFFT)
			pL, pR := partL[wIdx], partR[wIdx]
			for t := wIdx; t < mdxDimT; t += workers {
				start := t * mdxHop
				for ch, dst := range [][]float32{pL, pR} {
					reBase := (ch * 2) * plane
					imBase := (ch*2 + 1) * plane
					clear(inBuf)
					for f := range mdxDimF {
						c := complex(float64(spec[reBase+f*mdxDimT+t]), float64(spec[imBase+f*mdxDimT+t]))
						inBuf[f] = c
						if f > 0 && f < mdxNFFT/2 {
							inBuf[mdxNFFT-f] = cmplx.Conj(c)
						}
					}
					fft.transform(inBuf, outBuf, true)
					for i := range mdxNFFT {
						dst[start+i] += float32(real(outBuf[i])) * window[i]
					}
				}
			}
		}(w)
	}
	wg.Wait()

	for w := range workers {
		pL, pR := partL[w], partR[w]
		for i := range total {
			outL[i] += pL[i]
			outR[i] += pR[i]
		}
	}
	for i := range total {
		if winSq[i] > 1e-8 {
			outL[i] /= winSq[i]
			outR[i] /= winSq[i]
		}
	}
	return outL[pad : pad+mdxChunkSize], outR[pad : pad+mdxChunkSize]
}

// istftMDXMono averages L/R complex spectrograms before the inverse FFT,
// halving ISTFT work when the caller only needs mono vocals (since IFFT is linear).
func istftMDXMono(fft *mdxFFT, spec []float32, window []float32) []float32 {
	pad := mdxNFFT / 2
	total := mdxChunkSize + 2*pad
	out := make([]float32, total)
	winSq := make([]float32, total)
	plane := mdxDimF * mdxDimT

	for t := range mdxDimT {
		start := t * mdxHop
		for i := range mdxNFFT {
			winSq[start+i] += window[i] * window[i]
		}
	}

	workers := min(max(runtime.NumCPU(), 1), 8)
	parts := make([][]float32, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := range workers {
		parts[w] = make([]float32, total)
		go func(wIdx int) {
			defer wg.Done()
			inBuf := make([]complex128, mdxNFFT)
			outBuf := make([]complex128, mdxNFFT)
			dst := parts[wIdx]
			for t := wIdx; t < mdxDimT; t += workers {
				start := t * mdxHop
				clear(inBuf)
				for f := range mdxDimF {
					idx := f*mdxDimT + t
					re := 0.5 * (float64(spec[idx]) + float64(spec[2*plane+idx]))
					im := 0.5 * (float64(spec[plane+idx]) + float64(spec[3*plane+idx]))
					c := complex(re, im)
					inBuf[f] = c
					if f > 0 && f < mdxNFFT/2 {
						inBuf[mdxNFFT-f] = cmplx.Conj(c)
					}
				}
				fft.transform(inBuf, outBuf, true)
				for i := range mdxNFFT {
					dst[start+i] += float32(real(outBuf[i])) * window[i]
				}
			}
		}(w)
	}
	wg.Wait()

	for w := range workers {
		p := parts[w]
		for i := range total {
			out[i] += p[i]
		}
	}
	for i := range total {
		if winSq[i] > 1e-8 {
			out[i] /= winSq[i]
		}
	}
	return out[pad : pad+mdxChunkSize]
}

// vocalSeparator runs MDX-Net Kim_Vocal_2.onnx via zero-CGO purego ONNX Runtime.
type vocalSeparator struct {
	modelPath string
	libDir    string
	window    []float32
	fft       *mdxFFT

	mu   sync.Mutex
	sess *ortSession
}

func newVocalSeparator(folder, libDir string) *vocalSeparator {
	return &vocalSeparator{
		modelPath: filepath.Join(folder, vocalModelFile),
		libDir:    libDir,
		window:    hannWindow(mdxNFFT),
		fft:       newMDXFFT(),
	}
}

func (v *vocalSeparator) ready() bool {
	if _, err := os.Stat(v.modelPath); err != nil {
		return false
	}
	return findORTLibrary(v.libDir) != ""
}

func (v *vocalSeparator) release() {
	v.mu.Lock()
	if v.sess != nil {
		v.sess.close()
		v.sess = nil
	}
	v.mu.Unlock()
}

func (v *vocalSeparator) separate(pcm []byte) ([]byte, error) {
	nSamples := len(pcm) / 2
	if nSamples == 0 {
		return pcm, nil
	}
	mono16 := make([]float32, nSamples)
	for i := range nSamples {
		mono16[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:2*i+2]))) / 32768.0
	}
	mono44 := resampleLinear(mono16, vocalInRate, vocalModelRate, 0)
	vocL, vocR, err := v.separateStereo(mono44, mono44)
	if err != nil {
		return nil, err
	}
	vocMono44 := make([]float32, len(mono44))
	for i := range vocMono44 {
		vocMono44[i] = 0.5 * (vocL[i] + vocR[i])
	}
	vocMono16 := resampleLinear(vocMono44, vocalModelRate, vocalInRate, nSamples)
	out := make([]byte, len(pcm))
	for i := range nSamples {
		s := math.Round(float64(vocMono16[i]) * 32768.0)
		if s < -32768 {
			s = -32768
		} else if s > 32767 {
			s = 32767
		}
		binary.LittleEndian.PutUint16(out[2*i:2*i+2], uint16(int16(s)))
	}
	return out, nil
}

func (v *vocalSeparator) separateStereo(left, right []float32) ([]float32, []float32, error) {
	length := len(left)
	step := mdxChunkSize - 2*mdxMargin
	outL := make([]float32, length)
	outR := make([]float32, length)

	v.mu.Lock()
	defer v.mu.Unlock()
	if v.sess == nil {
		sess, err := newORTSession(v.modelPath, true, v.libDir)
		if err != nil {
			return nil, nil, err
		}
		v.sess = sess
	}

	isMono := len(left) > 0 && len(right) == len(left) && &left[0] == &right[0]
	chunkL := make([]float32, mdxChunkSize)
	var chunkR []float32
	if isMono {
		chunkR = chunkL
	} else {
		chunkR = make([]float32, mdxChunkSize)
	}
	shape := []int64{1, 4, mdxDimF, mdxDimT}

	for pos := 0; pos < length; pos += step {
		clear(chunkL)
		if !isMono {
			clear(chunkR)
		}
		srcStart := pos - mdxMargin
		srcEnd := srcStart + mdxChunkSize
		validL := max(0, srcStart)
		validR := min(length, srcEnd)
		dstL := validL - srcStart
		if validR > validL {
			copy(chunkL[dstL:], left[validL:validR])
			if !isMono {
				copy(chunkR[dstL:], right[validL:validR])
			}
		}
		maxAbs := float32(0)
		for _, s := range chunkL {
			if s < 0 {
				s = -s
			}
			if s > maxAbs {
				maxAbs = s
			}
		}
		if maxAbs < 1e-4 {
			continue
		}
		spec := stftMDX(v.fft, chunkL, chunkR, v.window)
		pred, _, err := v.sess.runFloat32(spec, shape)
		if err != nil {
			return nil, nil, err
		}
		for i := range pred {
			pred[i] *= mdxCompensate
		}
		take := min(step, length-pos)
		if isMono {
			sep := istftMDXMono(v.fft, pred, v.window)
			copy(outL[pos:pos+take], sep[mdxMargin:mdxMargin+take])
			copy(outR[pos:pos+take], sep[mdxMargin:mdxMargin+take])
		} else {
			sepL, sepR := istftMDX(v.fft, pred, v.window)
			copy(outL[pos:pos+take], sepL[mdxMargin:mdxMargin+take])
			copy(outR[pos:pos+take], sepR[mdxMargin:mdxMargin+take])
		}
	}
	return outL, outR, nil
}
