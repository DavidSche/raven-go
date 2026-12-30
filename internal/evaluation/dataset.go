package evaluation

import (
	"archive/zip"
	"bufio"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/DavidSche/raven-go/internal/scenario"
)

const (
	maxDatasetZipSize  = 200 * 1024 * 1024 // 200MB
	maxDatasetImages   = 500
	maxLabelLineLength = 1024
)

// Dataset 已加载的评估数据集。
type Dataset struct {
	Images     []ImageEntry
	ClassNames map[int]string // class_id → name（可能为空）
}

// ImageEntry 单张图像及其标注。
type ImageEntry struct {
	Name         string
	Image        image.Image
	GroundTruths []GroundTruth
}

// LoadDatasetFromZip 从 ZIP 加载 YOLO 格式数据集。
//
// 预期 ZIP 结构：
//
//	images/*.jpg|*.png      图像文件
//	labels/*.txt            标注文件（同名），每行：class_id cx cy w h（归一化）
//	classes.txt             （可选）每行一个类别名，行号 = class_id
//
// 标注与图像按文件名（不含扩展名）匹配。labels 可缺失（该图像视为负样本/背景图）。
func LoadDatasetFromZip(zipPath string, maxImages int) (*Dataset, error) {
	if maxImages <= 0 {
		maxImages = maxDatasetImages
	}

	// 文件大小校验
	info, err := os.Stat(zipPath)
	if err != nil {
		return nil, fmt.Errorf("stat dataset zip: %w", err)
	}
	if info.Size() > maxDatasetZipSize {
		return nil, fmt.Errorf("dataset zip exceeds %dMB limit", maxDatasetZipSize/(1024*1024))
	}

	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open dataset zip: %w", err)
	}
	defer r.Close()

	// 第一遍：收集图像与标注条目（按安全路径过滤）
	type imgEntry struct {
		name string
		f    *zip.File
	}
	var images []imgEntry
	labelMap := make(map[string]*zip.File) // baseName → label file
	var classesFile *zip.File

	for _, f := range r.File {
		cleanName, ok := scenario.SanitizeZipPath(f.Name)
		if !ok {
			return nil, fmt.Errorf("unsafe path in zip: %s", f.Name)
		}
		base := filepath.Base(cleanName)
		ext := strings.ToLower(filepath.Ext(base))
		stem := strings.TrimSuffix(base, ext)

		switch ext {
		case ".jpg", ".jpeg", ".png":
			images = append(images, imgEntry{name: cleanName, f: f})
		case ".txt":
			if stem == "classes" {
				classesFile = f
				continue
			}
			labelMap[stem] = f
		}
	}

	if len(images) == 0 {
		return nil, fmt.Errorf("no images found in dataset zip (expected images/*.jpg|*.png)")
	}

	// 按文件名排序保证评估顺序确定性
	sort.Slice(images, func(i, j int) bool {
		return images[i].name < images[j].name
	})

	// 限制图像数量
	if len(images) > maxImages {
		images = images[:maxImages]
	}

	// 加载类别名
	classNames := make(map[int]string)
	if classesFile != nil {
		if err := loadClassNames(classesFile, classNames); err != nil {
			return nil, fmt.Errorf("load classes.txt: %w", err)
		}
	}

	// 第二遍：解码图像 + 加载标注
	ds := &Dataset{ClassNames: classNames}
	for _, ie := range images {
		img, err := decodeZipImage(ie.f)
		if err != nil {
			return nil, fmt.Errorf("decode image %s: %w", ie.name, err)
		}

		stem := strings.TrimSuffix(filepath.Base(ie.name), filepath.Ext(ie.name))
		var gts []GroundTruth
		if lblFile, ok := labelMap[stem]; ok {
			gts, err = loadLabels(lblFile)
			if err != nil {
				return nil, fmt.Errorf("load labels for %s: %w", stem, err)
			}
		}

		ds.Images = append(ds.Images, ImageEntry{
			Name:         filepath.Base(ie.name),
			Image:        img,
			GroundTruths: gts,
		})
	}

	return ds, nil
}

// decodeZipImage 从 ZIP 条目解码图像。
func decodeZipImage(f *zip.File) (image.Image, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	img, _, err := image.Decode(rc)
	return img, err
}

// loadLabels 解析 YOLO 格式标注文件。
// 每行：class_id cx cy w h（均归一化 [0,1]），转换为 x1y1x2y2 角点格式。
func loadLabels(f *zip.File) ([]GroundTruth, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	var gts []GroundTruth
	scanner := bufio.NewScanner(io.LimitReader(rc, maxLabelLineLength*10000))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue // 跳过格式不完整的行
		}

		classID, err := strconv.Atoi(fields[0])
		if err != nil || classID < 0 {
			continue
		}
		cx, err1 := strconv.ParseFloat(fields[1], 64)
		cy, err2 := strconv.ParseFloat(fields[2], 64)
		w, err3 := strconv.ParseFloat(fields[3], 64)
		h, err4 := strconv.ParseFloat(fields[4], 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}

		gts = append(gts, GroundTruth{
			ClassID: classID,
			Box:     yoloToBox(cx, cy, w, h),
		})
	}

	return gts, scanner.Err()
}

// loadClassNames 加载 classes.txt（每行一个类别名）。
func loadClassNames(f *zip.File, names map[int]string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	scanner := bufio.NewScanner(rc)
	idx := 0
	for scanner.Scan() {
		name := strings.TrimSpace(scanner.Text())
		if name == "" {
			idx++
			continue
		}
		names[idx] = name
		idx++
	}
	return scanner.Err()
}

// yoloToBox 将 YOLO 归一化中心点格式转换为角点格式。
func yoloToBox(cx, cy, w, h float64) Box {
	x1 := cx - w/2
	y1 := cy - h/2
	x2 := cx + w/2
	y2 := cy + h/2
	// 裁剪到 [0,1]
	return Box{
		X1: clamp01(x1),
		Y1: clamp01(y1),
		X2: clamp01(x2),
		Y2: clamp01(y2),
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
