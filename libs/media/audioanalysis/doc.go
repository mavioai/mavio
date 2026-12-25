// Package audioanalysis runs zero-CGO in-core DSP analysis (EBU R128 loudness,
// fade-in/fade-out edges, BPM, musical key, energy/mood descriptors, waveform
// peaks and chroma acoustic fingerprint) on audio tracks via the embedded
// Rust/WASM dsp module.
package audioanalysis
