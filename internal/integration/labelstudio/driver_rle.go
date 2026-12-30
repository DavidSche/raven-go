package labelstudio

import (
	"fmt"
	"image"
	"image/color"
	"strings"
)

// maskToRLE converts an image.Gray mask to Label Studio RLE format.
// Returns the RLE data, the effective width and height used for encoding.
// When maskSimplify is enabled, the mask is downsampled by maskSimplifyScale
// to reduce RLE data size and rendering time (suitable for real-time video pipelines).
// For annotation tasks, keep maskSimplify=false for full precision.
func (d *LabelStudioDriver) maskToRLE(mask *image.Gray, imgW, imgH int) ([]int64, int, int) {
	if d.maskSimplify && d.maskSimplifyScale > 1 {
		simplified, newW, newH := simplifyMask(mask, imgW, imgH, d.maskSimplifyScale)
		d.log.Debugw("mask simplified", "origW", imgW, "origH", imgH, "newW", newW, "newH", newH, "scale", d.maskSimplifyScale)
		return encodeMaskToRLE(simplified, newW, newH), newW, newH
	}
	return encodeMaskToRLE(mask, imgW, imgH), imgW, imgH
}

// simplifyMask downsamples a mask by the given scale factor using area-based sampling.
// Any pixel in the source block being set causes the target pixel to be set,
// preserving mask coverage better than point sampling.
func simplifyMask(mask *image.Gray, imgW, imgH, scale int) (*image.Gray, int, int) {
	newW := (imgW + scale - 1) / scale
	newH := (imgH + scale - 1) / scale
	simplified := image.NewGray(image.Rect(0, 0, newW, newH))
	for y := 0; y < newH; y++ {
		for x := 0; x < newW; x++ {
			anySet := false
			for sy := y * scale; sy < (y+1)*scale && sy < imgH; sy++ {
				for sx := x * scale; sx < (x+1)*scale && sx < imgW; sx++ {
					if mask.GrayAt(sx, sy).Y > 0 {
						anySet = true
						break
					}
				}
				if anySet {
					break
				}
			}
			if anySet {
				simplified.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	return simplified, newW, newH
}

// encodeMaskToRLE encodes a mask to Label Studio RLE format at the given dimensions.
// The mask must already be at the target dimensions (encW x encH).
func encodeMaskToRLE(mask *image.Gray, encW, encH int) []int64 {
	bounds := mask.Bounds()
	if bounds.Dx() != encW || bounds.Dy() != encH {
		// Resize mask to match encoding dimensions if needed
		newMask := image.NewGray(image.Rect(0, 0, encW, encH))
		for y := 0; y < encH; y++ {
			for x := 0; x < encW; x++ {
				sx := x * bounds.Dx() / encW
				sy := y * bounds.Dy() / encH
				if sx < bounds.Dx() && sy < bounds.Dy() {
					newMask.SetGray(x, y, mask.GrayAt(sx, sy))
				}
			}
		}
		mask = newMask
	}

	// Label Studio brush RLE format:
	// 1. Flatten mask in row-major order (C order)
	// 2. Repeat each value 4 times (RGBA channels)
	// 3. Encode using Label Studio's custom binary RLE format
	totalPixels := encW * encH
	array := make([]uint8, totalPixels*4)
	for y := 0; y < encH; y++ {
		for x := 0; x < encW; x++ {
			idx := (y*encW + x) * 4
			v := mask.GrayAt(x, y).Y
			array[idx] = v
			array[idx+1] = v
			array[idx+2] = v
			array[idx+3] = v
		}
	}

	return encodeLSRLE(array)
}

// encodeLSRLE encodes a byte array using Label Studio's custom binary RLE format.
// The format consists of:
//   - 32 bits: array length
//   - 5 bits: wordsize - 1 (default 7 for wordsize=8)
//   - 16 bits: rle_sizes config (4 x 4-bit values, each minus 1: [2,3,7,15] for sizes [3,4,8,16])
//   - Variable length RLE data encoded as bit stream, packed into bytes
func encodeLSRLE(arr []uint8) []int64 {
	num := len(arr)
	rleSizes := []int{3, 4, 8, 16}

	// Build header bit string
	// 32 bits: array length
	header := fmt.Sprintf("%032b", num)
	// 5 bits: wordsize - 1 (wordsize=8)
	header += fmt.Sprintf("%05b", 8-1)
	// 16 bits: rle_sizes (4 x 4-bit values, each minus 1)
	for _, s := range rleSizes {
		header += fmt.Sprintf("%04b", s-1)
	}

	// Run-length encode the array
	runs := baseRLEEncode(arr)

	// Encode runs into bit string
	var outBits strings.Builder
	for _, r := range runs {
		length := r.length
		value := r.value

		if length == 1 {
			// Single value: 0 (1 bit) + 00 (2 bits, rle index) + 000 (3 bits, rle size value=0) + value (8 bits)
			outBits.WriteString("0")   // single value marker
			outBits.WriteString("00")  // rle size index 0
			outBits.WriteString("000") // rle size value 0
			outBits.WriteString(fmt.Sprintf("%08b", value))
		} else {
			// Series: 1 (1 bit) + rle_size_index (2 bits) + length_bits + value (8 bits)
			if length <= 8 {
				outBits.WriteString("1")  // series marker
				outBits.WriteString("00") // rle size index 0 (size 3)
				outBits.WriteString(fmt.Sprintf("%03b", length-1))
				outBits.WriteString(fmt.Sprintf("%08b", value))
			} else if length <= 16 {
				outBits.WriteString("1")  // series marker
				outBits.WriteString("01") // rle size index 1 (size 4)
				outBits.WriteString(fmt.Sprintf("%04b", length-1))
				outBits.WriteString(fmt.Sprintf("%08b", value))
			} else if length <= 256 {
				outBits.WriteString("1")  // series marker
				outBits.WriteString("10") // rle size index 2 (size 8)
				outBits.WriteString(fmt.Sprintf("%08b", length-1))
				outBits.WriteString(fmt.Sprintf("%08b", value))
			} else {
				// For very long runs, split into chunks of max 2^16
				remaining := length
				for remaining > 0 {
					chunk := remaining
					if chunk > 65536 {
						chunk = 65536
					}
					outBits.WriteString("1")  // series marker
					outBits.WriteString("11") // rle size index 3 (size 16)
					outBits.WriteString(fmt.Sprintf("%016b", chunk-1))
					outBits.WriteString(fmt.Sprintf("%08b", value))
					remaining -= chunk
				}
			}
		}
	}

	// Combine header + data, pad to 8-bit boundary
	// Python SDK: nzfill = 8 - len(base_str + out_str) % 8
	// This means when len % 8 == 0, nzfill = 8 (not 0)
	totalStr := header + outBits.String()
	nzfill := 8 - len(totalStr)%8
	for i := 0; i < nzfill; i++ {
		totalStr += "0"
	}

	// Convert bit string to bytes
	rle := make([]int64, 0, len(totalStr)/8)
	for i := 0; i < len(totalStr); i += 8 {
		var val int64
		for j := 0; j < 8 && i+j < len(totalStr); j++ {
			if totalStr[i+j] == '1' {
				val |= 1 << (7 - j)
			}
		}
		rle = append(rle, val)
	}

	return rle
}

type rleRun struct {
	length int
	value  uint8
}

func baseRLEEncode(arr []uint8) []rleRun {
	if len(arr) == 0 {
		return nil
	}
	var runs []rleRun
	currentVal := arr[0]
	currentLen := 1
	for i := 1; i < len(arr); i++ {
		if arr[i] == currentVal {
			currentLen++
		} else {
			runs = append(runs, rleRun{length: currentLen, value: currentVal})
			currentVal = arr[i]
			currentLen = 1
		}
	}
	runs = append(runs, rleRun{length: currentLen, value: currentVal})
	return runs
}
