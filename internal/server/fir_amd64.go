//go:build !purego

package server

var vectorFIR = hasAVX()

func hasAVX() bool

// downVector computes a positive multiple of 16 complex outputs.
//
//go:noescape
func downVector(dst, even, odd *complex128, n int)

// audioVector computes 3 to 6 output phases from the same 257 samples.
//
//go:noescape
func audioVector(x *[sincTaps]complex128, h *[6]*[sincTaps]float64, y *[6]complex128, n int)

// splitVector separates a positive multiple of 16 input pairs.
//
//go:noescape
func splitVector(src, even, odd *complex128, n int)

// decodeVector expands a positive multiple of eight unsigned IQ pairs.
//
//go:noescape
func decodeVector(src *byte, dst *complex128, n int)

// rateVector evaluates four independent DDC windows in tap order.
//
//go:noescape
func rateVector(x *[4]*[sincTaps]complex128, h *[4]*[sincTaps]float64, y *[4]complex128)
