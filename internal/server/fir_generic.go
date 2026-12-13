//go:build !amd64 || purego

package server

const vectorFIR = false

func downVector(dst, even, odd *complex128, n int) { panic("AVX unavailable") }

func audioVector(x *[sincTaps]complex128, h *[6]*[sincTaps]float64, y *[6]complex128, n int) {
	panic("AVX unavailable")
}

func splitVector(src, even, odd *complex128, n int)  { panic("AVX unavailable") }
func decodeVector(src *byte, dst *complex128, n int) { panic("AVX unavailable") }

func rateVector(x *[4]*[sincTaps]complex128, h *[4]*[sincTaps]float64, y *[4]complex128) {
	panic("AVX unavailable")
}
