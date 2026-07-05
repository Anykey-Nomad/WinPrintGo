//go:build !goexperiment.simd || !amd64 || noasm

package winprint

import "image"

// NRGBAToBGR converts an *image.NRGBA to a Bottom-Up 24-bit BGR byte buffer
// suitable for Windows GDI StretchDIBits. Each pixel is written as [B, G, R]
// with 4-byte row padding. The alpha channel is premultiplied during conversion.
//
// dst must be pre-allocated with at least ((width*3+3)&^3) * height bytes.
// The function reads src row-by-row from top (y=0) and writes dst bottom-up
// so that the first bytes in dst correspond to the bottom row of the image.
//
// This is the scalar fallback; see nrgba_bgr_simd.go for the SIMD version.
func NRGBAToBGR(src *image.NRGBA, dst []byte, dstRowStride int, width, height int) {
	if src == nil || len(dst) == 0 || width <= 0 || height <= 0 {
		return
	}

	srcStride := src.Stride

	for y := 0; y < height; y++ {
		srcOff := y * srcStride
		dstOff := (height - 1 - y) * dstRowStride

		for x := 0; x < width; x++ {
			si := srcOff + x*4
			di := dstOff + x*3

			a := uint16(src.Pix[si+3])
			dst[di+0] = uint8((uint16(src.Pix[si+2])*a + 127) / 255) // B
			dst[di+1] = uint8((uint16(src.Pix[si+1])*a + 127) / 255) // G
			dst[di+2] = uint8((uint16(src.Pix[si+0])*a + 127) / 255) // R
		}
	}
}
