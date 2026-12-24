package cad

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/winterlzd/openSolid/desktop/internal/formula"
)

const MaxDesignCSVBytes = 4 << 20

// Guard spreadsheet formula prefixes while preserving round-trip values,
// including literal apostrophes and expressions starting with a unary sign.
func quoteCSVCell(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "'=+-@\t\r\n") {
		return "'" + s
	}
	return s
}

func (d *Document) DesignCSV() (string, error) {
	b := d.designBindings()
	t := d.designCopy(b)
	names := map[string]bool{}
	for _, r := range t.Rows {
		for k := range r.Variables {
			names[k] = true
		}
	}
	vars := slices.Sorted(maps.Keys(names))
	head := []string{"id", "name", "active"}
	for _, k := range vars {
		head = append(head, "var:"+k)
	}
	for _, p := range b {
		head = append(head, "param:"+p.Key)
	}
	for _, f := range d.Features {
		head = append(head, "suppress:"+f.ID)
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write(head); err != nil {
		return "", err
	}
	for _, r := range t.Rows {
		fields := []string{quoteCSVCell(r.ID), quoteCSVCell(r.Name), strconv.FormatBool(r.ID == t.ActiveID)}
		for _, k := range vars {
			fields = append(fields, quoteCSVCell(r.Variables[k]))
		}
		for _, p := range b {
			fields = append(fields, quoteCSVCell(r.Parameters[p.Key]))
		}
		for _, f := range d.Features {
			fields = append(fields, strconv.FormatBool(r.Suppressed[f.ID]))
		}
		if err := w.Write(fields); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	if buf.Len() > MaxDesignCSVBytes {
		return "", fmt.Errorf("设计表超过 4 MiB")
	}
	return buf.String(), nil
}

func (d *Document) parseDesignCSV(src string, b []parameterBinding) (*DesignTable, error) {
	if len(src) > MaxDesignCSVBytes || !utf8.ValidString(src) {
		return nil, fmt.Errorf("设计表需为 4 MiB 以内的 UTF-8 CSV")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(src, "\ufeff")))
	head, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("无法读取设计表表头，%w", err)
	}
	old := d.designCopy(b)
	keys := map[string]int{}
	for i, h := range head {
		h = strings.TrimSpace(h)
		head[i] = h
		if _, ok := keys[h]; ok {
			return nil, fmt.Errorf("设计表列 %q 重复", h)
		}
		keys[h] = i
		prefix, key, _ := strings.Cut(h, ":")
		known := false
		switch prefix {
		case "var":
			known = formula.ValidName(key)
		case "param":
			_, known = old.active().Parameters[key]
		case "suppress":
			_, known = old.active().Suppressed[key]
		default:
			known = h == "id" || h == "name" || h == "active"
		}
		if !known {
			return nil, fmt.Errorf("未知设计表列 %q", h)
		}
	}
	if _, ok := keys["name"]; !ok {
		return nil, fmt.Errorf("设计表缺少 name 列")
	}
	t := &DesignTable{}
	for n := 2; ; n++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("设计表第 %d 行，%w", n, err)
		}
		if len(t.Rows) >= maxConfigurations {
			return nil, fmt.Errorf("最多允许 %d 个配置", maxConfigurations)
		}
		for i := range record {
			record[i] = strings.TrimPrefix(strings.TrimSpace(record[i]), "'")
		}
		name := record[keys["name"]]
		var id string
		if i, ok := keys["id"]; ok {
			id = record[i]
		}
		// Missing IDs on new rows are minted locally, never taken from
		// another document. A partial table inherits omitted columns.
		source := old.active()
		if id != "" {
			source = old.row(id)
			if source == nil {
				return nil, fmt.Errorf("第 %d 行指定未知配置 %s，新增行请留空 id", n, id)
			}
		} else {
			id = d.NewID("cfg")
		}
		r := &DesignRow{ID: id, Name: name, Variables: maps.Clone(source.Variables), Parameters: maps.Clone(source.Parameters), Suppressed: maps.Clone(source.Suppressed)}
		edits := map[string]string{}
		for i, h := range head {
			v := record[i]
			prefix, key, _ := strings.Cut(h, ":")
			switch prefix {
			case "var":
				if v == "" {
					delete(r.Variables, key)
				} else {
					r.Variables[key] = v
				}
			case "param":
				if v == "" {
					return nil, fmt.Errorf("第 %d 行参数 %s 不能为空", n, key)
				}
				r.Parameters[key] = v
				if v != source.Parameters[key] {
					edits[key] = v
				}
			case "suppress", "active":
				flag, err := strconv.ParseBool(v)
				if err != nil {
					return nil, fmt.Errorf("第 %d 行 %s 应为 true 或 false", n, h)
				}
				if h == "active" {
					if !flag {
						continue
					}
					if t.ActiveID != "" {
						return nil, fmt.Errorf("设计表只能有一个活动配置")
					}
					t.ActiveID = id
				} else {
					r.Suppressed[key] = flag
				}
			}
		}
		if err := r.syncCircleParameters(edits); err != nil {
			return nil, fmt.Errorf("设计表第 %d 行，%w", n, err)
		}
		t.Rows = append(t.Rows, r)
	}
	if len(t.Rows) == 0 {
		return nil, fmt.Errorf("设计表中没有配置")
	}
	if _, ok := keys["active"]; !ok {
		t.ActiveID = t.Rows[0].ID
	}
	if t.ActiveID == "" {
		return nil, fmt.Errorf("请将一行 active 设为 true")
	}
	return t, nil
}
