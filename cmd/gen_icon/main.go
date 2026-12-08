package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func clamp(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v + 0.5)
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

func blend(dst, src color.RGBA) color.RGBA {
	sa := float64(src.A) / 255.0
	da := float64(dst.A) / 255.0
	outA := sa + da*(1-sa)
	if outA <= 0 {
		return color.RGBA{}
	}
	r := (float64(src.R)*sa + float64(dst.R)*da*(1-sa)) / outA
	g := (float64(src.G)*sa + float64(dst.G)*da*(1-sa)) / outA
	b := (float64(src.B)*sa + float64(dst.B)*da*(1-sa)) / outA
	return color.RGBA{clamp(r), clamp(g), clamp(b), clamp(outA * 255)}
}

func roundedRectSDF(x, y, cx, cy, hw, hh, r float64) float64 {
	dx := math.Abs(x-cx) - (hw - r)
	dy := math.Abs(y-cy) - (hh - r)
	out := math.Hypot(math.Max(dx, 0), math.Max(dy, 0))
	in := math.Min(math.Max(dx, dy), 0)
	return out + in - r
}

func resizeBox(src *image.RGBA, targetSize int) *image.RGBA {
	srcSize := src.Bounds().Dx()
	dst := image.NewRGBA(image.Rect(0, 0, targetSize, targetSize))
	scale := float64(srcSize) / float64(targetSize)

	for y := 0; y < targetSize; y++ {
		for x := 0; x < targetSize; x++ {
			x0 := int(float64(x) * scale)
			y0 := int(float64(y) * scale)
			x1 := int(math.Ceil(float64(x+1) * scale))
			y1 := int(math.Ceil(float64(y+1) * scale))
			if x1 > srcSize {
				x1 = srcSize
			}
			if y1 > srcSize {
				y1 = srcSize
			}
			var r, g, b, a, count uint32
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := src.RGBAAt(sx, sy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
					count++
				}
			}
			if count == 0 {
				count = 1
			}
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(r / count),
				G: uint8(g / count),
				B: uint8(b / count),
				A: uint8(a / count),
			})
		}
	}
	return dst
}

// 生成 Windows 原生 32 位 BGRA DIB 多尺寸标准 ICO
func buildStandardICO(base *image.RGBA, sizes []int) []byte {
	type entry struct {
		size int
		blob []byte
	}
	var entries []entry

	for _, s := range sizes {
		img := resizeBox(base, s)
		var b bytes.Buffer

		// BITMAPINFOHEADER (40 bytes)
		_ = binary.Write(&b, binary.LittleEndian, uint32(40))
		_ = binary.Write(&b, binary.LittleEndian, int32(s))
		_ = binary.Write(&b, binary.LittleEndian, int32(s*2)) // XOR + AND mask 高度
		_ = binary.Write(&b, binary.LittleEndian, uint16(1))
		_ = binary.Write(&b, binary.LittleEndian, uint16(32))
		_ = binary.Write(&b, binary.LittleEndian, uint32(0))
		_ = binary.Write(&b, binary.LittleEndian, uint32(s*s*4))
		_ = binary.Write(&b, binary.LittleEndian, int32(0))
		_ = binary.Write(&b, binary.LittleEndian, int32(0))
		_ = binary.Write(&b, binary.LittleEndian, uint32(0))
		_ = binary.Write(&b, binary.LittleEndian, uint32(0))

		// 像素数据：自底向上，BGRA 顺序
		for y := s - 1; y >= 0; y-- {
			for x := 0; x < s; x++ {
				c := img.RGBAAt(x, y)
				b.WriteByte(c.B)
				b.WriteByte(c.G)
				b.WriteByte(c.R)
				b.WriteByte(c.A)
			}
		}

		// AND 掩码（4字节对齐，全 0）
		andRowBytes := ((s + 31) / 32) * 4
		b.Write(make([]byte, andRowBytes*s))

		entries = append(entries, entry{size: s, blob: b.Bytes()})
	}

	var ico bytes.Buffer
	// ICONDIR (6 bytes)
	_ = binary.Write(&ico, binary.LittleEndian, uint16(0))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
	_ = binary.Write(&ico, binary.LittleEndian, uint16(len(entries)))

	offset := uint32(6 + 16*len(entries))
	for _, e := range entries {
		dim := byte(e.size)
		if e.size >= 256 {
			dim = 0
		}
		ico.WriteByte(dim)
		ico.WriteByte(dim)
		ico.WriteByte(0)
		ico.WriteByte(0)
		_ = binary.Write(&ico, binary.LittleEndian, uint16(1))
		_ = binary.Write(&ico, binary.LittleEndian, uint16(32))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(len(e.blob)))
		_ = binary.Write(&ico, binary.LittleEndian, offset)
		offset += uint32(len(e.blob))
	}

	for _, e := range entries {
		ico.Write(e.blob)
	}
	return ico.Bytes()
}

func main() {
	const size = 512
	const ss = 2
	const hi = size * ss

	hiImg := image.NewRGBA(image.Rect(0, 0, hi, hi))

	for y := 0; y < hi; y++ {
		for x := 0; x < hi; x++ {
			fx, fy := float64(x), float64(y)
			nx, ny := fx/hi, fy/hi

			sdf := roundedRectSDF(fx, fy, hi/2.0, hi/2.0, hi*0.46, hi*0.46, hi*0.22)
			if sdf > 1.5 {
				continue
			}
			maskAlpha := 1.0
			if sdf > -1.5 {
				maskAlpha = float64(clamp((1.5-sdf)/3.0*255)) / 255.0
			}

			// 极光深蓝渐变底色
			t := nx*0.5 + ny*0.7
			bg := color.RGBA{
				R: clamp(lerp(13, 37, t)),
				G: clamp(lerp(22, 99, t)),
				B: clamp(lerp(56, 235, t)),
				A: 255,
			}

			// 右上角青色光晕
			glowDist := math.Hypot(nx-0.68, ny-0.30)
			if glowDist < 0.48 {
				ga := (1.0 - glowDist/0.48)
				ga = ga * ga * 0.55
				bg = blend(bg, color.RGBA{56, 189, 248, clamp(ga * 255)})
			}

			// 暖金日轮
			sunDist := math.Hypot(nx-0.67, ny-0.31)
			if sunDist < 0.15 {
				st := (ny - 0.16) / 0.30
				sa := 1.0
				if sunDist > 0.144 {
					sa = (0.15 - sunDist) / 0.006
				}
				sunCol := color.RGBA{
					R: clamp(lerp(254, 249, st)),
					G: clamp(lerp(240, 115, st)),
					B: clamp(lerp(138, 22, st)),
					A: clamp(sa * 255),
				}
				bg = blend(bg, sunCol)
			}

			// 远景深蓝山峦
			ridge1 := 0.61 - 0.16*math.Exp(-math.Pow((nx-0.36)/0.22, 2)) - 0.09*math.Exp(-math.Pow((nx-0.75)/0.25, 2))
			if ny > ridge1 {
				fa := math.Min(1.0, (ny-ridge1)*220)
				bg = blend(bg, color.RGBA{23, 37, 84, clamp(fa * 230)})
			}

			// 前景液态玻璃山峰 + 边缘亮线
			ridge2 := 0.69 - 0.23*math.Exp(-math.Pow((nx-0.60)/0.23, 2)) - 0.12*math.Exp(-math.Pow((nx-0.24)/0.20, 2))
			if ny > ridge2 {
				fa := math.Min(1.0, (ny-ridge2)*220)
				glassT := (ny - ridge2) / 0.45
				glassCol := color.RGBA{
					R: clamp(lerp(240, 125, glassT)),
					G: clamp(lerp(249, 211, glassT)),
					B: clamp(lerp(255, 252, glassT)),
					A: clamp(fa * lerp(195, 110, glassT)),
				}
				bg = blend(bg, glassCol)

				if ny-ridge2 < 0.011 {
					bg = blend(bg, color.RGBA{255, 255, 255, clamp(fa * 220)})
				}
			}

			// 外框高光边框
			if sdf > -6.0 && sdf <= 1.5 {
				rim := 1.0 - math.Abs(sdf+2.0)/4.0
				if rim > 0 {
					rimAlpha := rim * lerp(0.65, 0.20, ny)
					bg = blend(bg, color.RGBA{255, 255, 255, clamp(rimAlpha * 255)})
				}
			}

			bg.A = clamp(float64(bg.A) * maskAlpha)
			hiImg.SetRGBA(x, y, bg)
		}
	}

	out := resizeBox(hiImg, size)

	_ = os.MkdirAll("build/windows", 0755)

	// 1. 保存 PNG
	if f, err := os.Create("build/appicon.png"); err == nil {
		_ = png.Encode(f, out)
		f.Close()
	}

	// 2. 保存标准多尺寸 ICO (16, 32, 48, 256)
	icoBytes := buildStandardICO(out, []int{16, 32, 48, 256})
	if err := os.WriteFile("build/windows/icon.ico", icoBytes, 0644); err != nil {
		fmt.Println("写入 ICO 失败:", err)
		return
	}

	fmt.Println("图标生成成功: build/appicon.png 与 build/windows/icon.ico")
}
