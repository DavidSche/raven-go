package labelstudio

import (
	"fmt"
	"image"
	"image/color"
	"testing"
)

func TestRLECompare(t *testing.T) {
	// Python: mask = np.zeros((10, 20), dtype=np.uint8)  -> 10 rows x 20 cols
	// Go: image.NewGray(image.Rect(0, 0, width, height)) -> width=20, height=10
	// mask[2:5, 3:8] = 1 -> rows 2-4, cols 3-7

	// Test 1: Simple 10x20 mask (height=10, width=20)
	mask1 := image.NewGray(image.Rect(0, 0, 20, 10))
	for y := 2; y < 5; y++ {
		for x := 3; x < 8; x++ {
			mask1.SetGray(x, y, color.Gray{Y: 1})
		}
	}

	// Debug: print the intermediate array
	totalPixels := 20 * 10
	array := make([]uint8, totalPixels*4)
	for y := 0; y < 10; y++ {
		for x := 0; x < 20; x++ {
			idx := (y*20 + x) * 4
			v := mask1.GrayAt(x, y).Y
			array[idx] = v
			array[idx+1] = v
			array[idx+2] = v
			array[idx+3] = v
		}
	}
	fmt.Println("Array length:", len(array))
	fmt.Println("Array first 40:", array[:40])

	runs := baseRLEEncode(array)
	fmt.Println("Go runs:")
	for i, r := range runs {
		fmt.Printf("  length=%d, value=%d\n", r.length, r.value)
		if i > 20 {
			fmt.Println("  ...")
			break
		}
	}

	rle1 := encodeMaskToRLE(mask1, 20, 10)
	expected1 := []int64{0, 0, 3, 32, 57, 27, 254, 171, 0, 194, 96, 56, 236, 3, 9, 128, 227, 176, 12, 38, 3, 192, 111, 192, 0}
	fmt.Println("Test 1 (10x20):")
	fmt.Println("Go RLE:", rle1)
	fmt.Println("Py RLE:", expected1)
	compareRLE(t, rle1, expected1, "Test 1")

	// Test 2: All zeros
	mask2 := image.NewGray(image.Rect(0, 0, 5, 5))
	rle2 := encodeMaskToRLE(mask2, 5, 5)
	expected2 := []int64{0, 0, 0, 100, 57, 27, 254, 99, 0, 0}
	fmt.Println("Test 2 (5x5 all zeros):")
	fmt.Println("Go RLE:", rle2)
	fmt.Println("Py RLE:", expected2)
	compareRLE(t, rle2, expected2, "Test 2")

	// Test 3: All ones
	mask3 := image.NewGray(image.Rect(0, 0, 5, 5))
	for y := 0; y < 5; y++ {
		for x := 0; x < 5; x++ {
			mask3.SetGray(x, y, color.Gray{Y: 1})
		}
	}
	rle3 := encodeMaskToRLE(mask3, 5, 5)
	expected3 := []int64{0, 0, 0, 100, 57, 27, 254, 99, 1, 0}
	fmt.Println("Test 3 (5x5 all ones):")
	fmt.Println("Go RLE:", rle3)
	fmt.Println("Py RLE:", expected3)
	compareRLE(t, rle3, expected3, "Test 3")
}

func compareRLE(t *testing.T, got, expected []int64, name string) {
	if len(got) != len(expected) {
		t.Errorf("%s: length mismatch: got %d, expected %d", name, len(got), len(expected))
		t.Errorf("  got:      %v", got)
		t.Errorf("  expected: %v", expected)
		return
	}
	match := true
	for i := range got {
		if got[i] != expected[i] {
			match = false
			break
		}
	}
	if !match {
		t.Errorf("%s: values mismatch", name)
		t.Errorf("  got:      %v", got)
		t.Errorf("  expected: %v", expected)
	} else {
		t.Logf("%s: PASS", name)
	}
}
