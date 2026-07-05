//go:build goexperiment.simd && amd64 && !noasm

package winprint

import (
	"image"
	"simd/archsimd"
)

// NRGBAToBGR converts an *image.NRGBA to a Bottom-Up 24-bit BGR byte buffer
// suitable for Windows GDI StretchDIBits. Each pixel is written as [B, G, R]
// with 4-byte row padding. The alpha channel is premultiplied during conversion.
//
// dst must be pre-allocated with at least ((width*3+3)&^3) * height bytes.
// The function reads src row-by-row from top (y=0) and writes dst bottom-up
// so that the first bytes in dst correspond to the bottom row of the image.
//
// Phase 2: processes 8 pixels per pass using 4 Float32x8 vectors
// simultaneously (each handles 2 NRGBA pixels = 8 channels). All 4
// SIMD chains run before any Store, allowing better instruction pipelining.
// A scalar tail handles remaining pixels when width % 8 != 0.
//
// The premultiplication math uses float32 which is exact for uint8 products
// (max 255×255 = 65025, well within float32's 24-bit mantissa).
func NRGBAToBGR(src *image.NRGBA, dst []byte, dstRowStride int, width, height int) {
	if src == nil || len(dst) == 0 || width <= 0 || height <= 0 {
		return
	}

	srcStride := src.Stride
	inv255 := float32(1.0 / 255.0)

	// Pre-load constant vectors outside the hot loop.
	zeroVec := archsimd.LoadFloat32x8([]float32{0, 0, 0, 0, 0, 0, 0, 0})
	maxVec := archsimd.LoadFloat32x8([]float32{255, 255, 255, 255, 255, 255, 255, 255})
	vec127 := archsimd.LoadFloat32x8([]float32{127, 127, 127, 127, 127, 127, 127, 127})
	vecInv255 := archsimd.LoadFloat32x8([]float32{
		inv255, inv255, inv255, inv255,
		inv255, inv255, inv255, inv255,
	})

	for y := 0; y < height; y++ {
		// Read from top of source, write to bottom of destination (Bottom-Up DIB)
		srcOff := y * srcStride
		dstOff := (height - 1 - y) * dstRowStride

		x := 0

		// --- SIMD path: process 8 pixels per pass (4 × Float32x8, unrolled) ---
		for ; x+8 <= width; x += 8 {
			di := dstOff + x*3
			pix := src.Pix[srcOff+x*4:] // base of 8 NRGBA pixels = 32 bytes

			// --- Pair 0: pixels 0,1 → channels [R0,G0,B0,A0,R1,G1,B1,A1] ---
			var p0 [8]float32
			p0[0] = float32(pix[0]); p0[1] = float32(pix[1]); p0[2] = float32(pix[2]); p0[3] = float32(pix[3])
			p0[4] = float32(pix[4]); p0[5] = float32(pix[5]); p0[6] = float32(pix[6]); p0[7] = float32(pix[7])
			var a0 [8]float32
			a0[0] = p0[3]; a0[1] = p0[3]; a0[2] = p0[3]; a0[3] = p0[3]
			a0[4] = p0[7]; a0[5] = p0[7]; a0[6] = p0[7]; a0[7] = p0[7]
			v0 := archsimd.LoadFloat32x8(p0[:]).Mul(archsimd.LoadFloat32x8(a0[:])).Add(vec127).Mul(vecInv255)
			v0 = v0.Max(zeroVec).Min(maxVec)

			// --- Pair 1: pixels 2,3 ---
			var p1 [8]float32
			p1[0] = float32(pix[8]); p1[1] = float32(pix[9]); p1[2] = float32(pix[10]); p1[3] = float32(pix[11])
			p1[4] = float32(pix[12]); p1[5] = float32(pix[13]); p1[6] = float32(pix[14]); p1[7] = float32(pix[15])
			var a1 [8]float32
			a1[0] = p1[3]; a1[1] = p1[3]; a1[2] = p1[3]; a1[3] = p1[3]
			a1[4] = p1[7]; a1[5] = p1[7]; a1[6] = p1[7]; a1[7] = p1[7]
			v1 := archsimd.LoadFloat32x8(p1[:]).Mul(archsimd.LoadFloat32x8(a1[:])).Add(vec127).Mul(vecInv255)
			v1 = v1.Max(zeroVec).Min(maxVec)

			// --- Pair 2: pixels 4,5 ---
			var p2 [8]float32
			p2[0] = float32(pix[16]); p2[1] = float32(pix[17]); p2[2] = float32(pix[18]); p2[3] = float32(pix[19])
			p2[4] = float32(pix[20]); p2[5] = float32(pix[21]); p2[6] = float32(pix[22]); p2[7] = float32(pix[23])
			var a2 [8]float32
			a2[0] = p2[3]; a2[1] = p2[3]; a2[2] = p2[3]; a2[3] = p2[3]
			a2[4] = p2[7]; a2[5] = p2[7]; a2[6] = p2[7]; a2[7] = p2[7]
			v2 := archsimd.LoadFloat32x8(p2[:]).Mul(archsimd.LoadFloat32x8(a2[:])).Add(vec127).Mul(vecInv255)
			v2 = v2.Max(zeroVec).Min(maxVec)

			// --- Pair 3: pixels 6,7 ---
			var p3 [8]float32
			p3[0] = float32(pix[24]); p3[1] = float32(pix[25]); p3[2] = float32(pix[26]); p3[3] = float32(pix[27])
			p3[4] = float32(pix[28]); p3[5] = float32(pix[29]); p3[6] = float32(pix[30]); p3[7] = float32(pix[31])
			var a3 [8]float32
			a3[0] = p3[3]; a3[1] = p3[3]; a3[2] = p3[3]; a3[3] = p3[3]
			a3[4] = p3[7]; a3[5] = p3[7]; a3[6] = p3[7]; a3[7] = p3[7]
			v3 := archsimd.LoadFloat32x8(p3[:]).Mul(archsimd.LoadFloat32x8(a3[:])).Add(vec127).Mul(vecInv255)
			v3 = v3.Max(zeroVec).Min(maxVec)

			// --- Extract BGR bytes from all 4 results (swap R↔B, drop A) ---
			var o0, o1, o2, o3 [8]float32
			v0.Store(o0[:])
			v1.Store(o1[:])
			v2.Store(o2[:])
			v3.Store(o3[:])

			// Pair 0: [R0,G0,B0,_,R1,G1,B1,_] → [B0,G0,R0,B1,G1,R1]
			dst[di+0] = uint8(o0[2]); dst[di+1] = uint8(o0[1]); dst[di+2] = uint8(o0[0])
			dst[di+3] = uint8(o0[6]); dst[di+4] = uint8(o0[5]); dst[di+5] = uint8(o0[4])
			// Pair 1
			dst[di+6] = uint8(o1[2]); dst[di+7] = uint8(o1[1]); dst[di+8] = uint8(o1[0])
			dst[di+9] = uint8(o1[6]); dst[di+10] = uint8(o1[5]); dst[di+11] = uint8(o1[4])
			// Pair 2
			dst[di+12] = uint8(o2[2]); dst[di+13] = uint8(o2[1]); dst[di+14] = uint8(o2[0])
			dst[di+15] = uint8(o2[6]); dst[di+16] = uint8(o2[5]); dst[di+17] = uint8(o2[4])
			// Pair 3
			dst[di+18] = uint8(o3[2]); dst[di+19] = uint8(o3[1]); dst[di+20] = uint8(o3[0])
			dst[di+21] = uint8(o3[6]); dst[di+22] = uint8(o3[5]); dst[di+23] = uint8(o3[4])
		}

		// --- Scalar tail: remaining pixels (< 8 left) ---
		for ; x < width; x++ {
			si := srcOff + x*4
			di := dstOff + x*3

			a := uint16(src.Pix[si+3])

			// Premultiply alpha: result = (channel * alpha + 127) / 255
			dst[di+0] = uint8((uint16(src.Pix[si+2])*a + 127) / 255) // B
			dst[di+1] = uint8((uint16(src.Pix[si+1])*a + 127) / 255) // G
			dst[di+2] = uint8((uint16(src.Pix[si+0])*a + 127) / 255) // R
		}
	}
}
