## raven {{ .TagName }}

{{ if .PreviousTag }}自 **{{ .PreviousTag }}** 以来的变更（共 {{ len .Commits }} 个提交）：{{ else }}🎉 首次发版{{ end }}

{{ range .Commits -}}
- {{ .MessageHeadline }}{{ if .Author.Login }}（[@{{ .Author.Login }}]({{ .URL }})）{{ end }}
{{ end }}

---
_本说明由 GitHub Actions 自动生成（`release.yml` → `gh release create --notes-template`），资产清单见下方 Assets。_
