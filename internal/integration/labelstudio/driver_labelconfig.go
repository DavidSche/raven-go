package labelstudio

import (
	"encoding/xml"
	"strings"
)

// labelTagInfo holds parsed information about a label control tag
type labelTagInfo struct {
	FromName string
	ToName   string
	Type     string // "brushlabels", "rectanglelabels", "keypointlabels", etc.
	Labels   []string
}

type labelConfigInfo struct {
	tags []labelTagInfo
}

func (info *labelConfigInfo) firstOfType(typeOrder ...string) *labelTagInfo {
	for _, t := range typeOrder {
		lsType := strings.ToLower(t)
		for i := range info.tags {
			if info.tags[i].Type == lsType {
				return &info.tags[i]
			}
		}
	}
	return nil
}

// parseLabelConfig parses the Label Studio labeling configuration XML
// and extracts control tag information (name, toName, type, labels).
func parseLabelConfig(config string) *labelConfigInfo {
	info := &labelConfigInfo{}

	decoder := xml.NewDecoder(strings.NewReader(config))
	var currentTagIdx int = -1
	var inLabel bool

	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}

		switch t := token.(type) {
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "brushlabels", "rectanglelabels", "keypointlabels", "polygonlabels":
				tag := labelTagInfo{
					Type: strings.ToLower(t.Name.Local),
				}
				for _, attr := range t.Attr {
					switch strings.ToLower(attr.Name.Local) {
					case "name":
						tag.FromName = attr.Value
					case "toname":
						tag.ToName = attr.Value
					}
				}
				info.tags = append(info.tags, tag)
				currentTagIdx = len(info.tags) - 1
			case "label":
				inLabel = true
				var labelValue string
				for _, attr := range t.Attr {
					if strings.ToLower(attr.Name.Local) == "value" {
						labelValue = attr.Value
					}
				}
				if currentTagIdx >= 0 && labelValue != "" {
					info.tags[currentTagIdx].Labels = append(info.tags[currentTagIdx].Labels, labelValue)
				}
			}
		case xml.EndElement:
			switch strings.ToLower(t.Name.Local) {
			case "brushlabels", "rectanglelabels", "keypointlabels", "polygonlabels":
				currentTagIdx = -1
			case "label":
				inLabel = false
			}
		case xml.CharData:
			if inLabel && currentTagIdx >= 0 {
				val := strings.TrimSpace(string(t))
				if val != "" {
					info.tags[currentTagIdx].Labels = append(info.tags[currentTagIdx].Labels, val)
				}
			}
		}
	}

	return info
}
