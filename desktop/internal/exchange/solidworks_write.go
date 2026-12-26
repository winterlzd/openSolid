package exchange

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func swString(text string) []byte {
	chars := utf16.Encode([]rune(text))
	b := []byte{0xff, 0xfe, 0xff, byte(min(len(chars), 255))}
	if len(chars) >= 255 {
		b = binary.LittleEndian.AppendUint16(b, uint16(len(chars)))
	}
	for _, c := range chars {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

func IsSolidWorksFormat(format string) bool {
	return format == "sldprt" || format == "sldasm" || format == "slddrw"
}

func ValidateSolidWorksExtension(format, path string) error {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if (IsSolidWorksFormat(format) || IsSolidWorksFormat(ext)) && format != ext {
		return fmt.Errorf("导出格式 %s 与文件扩展名 %s 不一致", format, filepath.Ext(path))
	}
	return nil
}

// Modern SOLIDWORKS stream storage. Offsets are relative to the eight-byte
// prefix. Headers contain final sizes and CRCs, with no trailing descriptors.
// The offline writer targets saved geometry, instances and sheet display data.
// It does not synthesize native feature definitions or claim host acceptance.
type swArchive struct {
	data, directory bytes.Buffer
	tokens          [20]byte
	count           int
}

func (a *swArchive) add(key string, raw []byte) error {
	return a.addContext(context.Background(), key, raw)
}

func (a *swArchive) addContext(ctx context.Context, key string, raw []byte) error {
	if len(raw) > partLimit || len(key) == 0 || len(key) > 1024 || a.count >= 65535 {
		return fmt.Errorf("SOLIDWORKS 数据流超限")
	}
	var compressed bytes.Buffer
	if err := deflateEntry(ctx, &compressed, raw, flate.BestCompression); err != nil {
		return err
	}
	if a.count == 0 {
		rand.Read(a.tokens[:])
		binary.BigEndian.PutUint32(a.tokens[4:8], 4)
		a.data.Write(a.tokens[:8])
	}
	name := []byte(key)
	for i, c := range name {
		name[i] = bits.RotateLeft8(c, -4)
	}
	if a.data.Len()+compressed.Len()+a.directory.Len()+2*len(name)+98 > partLimit {
		return fmt.Errorf("SOLIDWORKS 文件超过 128 MiB")
	}
	le := binary.LittleEndian
	var h [30]byte
	copy(h[:4], a.tokens[8:12])
	le.PutUint16(h[4:], 20)
	le.PutUint16(h[6:], 6)
	le.PutUint16(h[8:], 8)
	le.PutUint32(h[10:], uint32(0x20+a.count))
	le.PutUint32(h[14:], crc32.ChecksumIEEE(raw))
	le.PutUint32(h[18:], uint32(compressed.Len()))
	le.PutUint32(h[22:], uint32(len(raw)))
	le.PutUint16(h[26:], uint16(len(name)))
	var d [46]byte
	copy(d[:4], a.tokens[12:16])
	le.PutUint16(d[4:], 20)
	copy(d[6:], h[4:])
	le.PutUint32(d[42:], uint32(a.data.Len()-8))
	a.directory.Write(d[:])
	a.directory.Write(name)
	a.data.Write(h[:])
	a.data.Write(name)
	a.data.Write(compressed.Bytes())
	a.count++
	return nil
}

func (a *swArchive) save(path string) error {
	return createPartFile(path, a.write)
}

func (a *swArchive) write(w io.Writer) error {
	if a.count == 0 {
		return fmt.Errorf("SOLIDWORKS 文件为空")
	}
	var end [22]byte
	copy(end[:4], a.tokens[16:])
	le := binary.LittleEndian
	le.PutUint16(end[8:], uint16(a.count))
	le.PutUint16(end[10:], uint16(a.count))
	le.PutUint32(end[12:], uint32(a.directory.Len()))
	le.PutUint32(end[16:], uint32(a.data.Len()-8))
	_, err := io.Copy(w, io.MultiReader(&a.data, &a.directory, bytes.NewReader(end[:])))
	return err
}

func (a *swArchive) properties(items ...[2]string) error {
	var b bytes.Buffer
	b.WriteString(xml.Header + `<Properties><propertySection>`)
	for i, item := range items {
		fmt.Fprintf(&b, `<property id="%d" name="`, i+2)
		if err := xml.EscapeText(&b, []byte(item[0])); err != nil {
			return err
		}
		b.WriteString(`"><lpwstr>`)
		if err := xml.EscapeText(&b, []byte(item[1])); err != nil {
			return err
		}
		b.WriteString(`</lpwstr></property>`)
	}
	b.WriteString(`</propertySection></Properties>`)
	return a.add("docProps/ISolidWorksInformation.xml", b.Bytes())
}

// Each partition section consists of a GUID, bounded zlib chunks and a
// terminating pair of zero lengths. The outer stream uses raw DEFLATE.
func swPartition(ctx context.Context, data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte("PS\x00\x00")) || len(data) > partLimit {
		return nil, fmt.Errorf("无效的 Parasolid 分区")
	}
	var b bytes.Buffer
	b.Write([]byte{0, 0, 0, 0, 0x23, 0x1d, 0xd5, 0x71, 0xda, 0x81, 0x48, 0xa2, 0xa8, 0x58, 0x98, 0xb2, 0x1b, 0x89, 0xef, 0x99})
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := min(1<<20, len(data))
		at := b.Len()
		b.Write(make([]byte, 8))
		z := zlib.NewWriter(&b)
		if _, err := z.Write(data[:n]); err != nil {
			return nil, err
		}
		if err := z.Close(); err != nil {
			return nil, err
		}
		binary.LittleEndian.PutUint32(b.Bytes()[at:], uint32(n))
		binary.LittleEndian.PutUint32(b.Bytes()[at+4:], uint32(b.Len()-at-8))
		data = data[n:]
	}
	b.Write(make([]byte, 8))
	binary.LittleEndian.PutUint32(b.Bytes(), uint32(b.Len()-4))
	return b.Bytes(), nil
}

// A configuration's material name in KeyWords must agree with the exact
// library/name/id in MATERIALTREE. DENS is in kg/m³, including for mm parts.
func (a *swArchive) partConfiguration(style cad.ProductStyle) error {
	var label bytes.Buffer
	if style.Material != "" {
		if !validSWLabel(style.Material) || strings.ContainsAny(style.Material, "<|\uFFFD") || !cad.ValidSourceDensity(style.Density) {
			return fmt.Errorf("无法写入 SLDPRT 的材料名称或密度")
		}
		if err := xml.EscapeText(&label, []byte(style.Material)); err != nil {
			return err
		}
		tree := fmt.Sprintf(xml.Header+`<materials xmlns="%s"><classification><material name="openSolid|%s" matid="1"><physicalproperties><DENS value="%s"/></physicalproperties></material></classification><configurationslist><configuration name="Default" material="openSolid|%s|1"/></configurationslist></materials>`,
			swMaterialNamespace, label.String(), strconv.FormatFloat(style.Density, 'g', -1, 64), label.String())
		if err := a.add("swXmlContents/MATERIALTREE", []byte(tree)); err != nil {
			return err
		}
	}
	keys := "\x86" + xml.Header + `<Keywords Name="Part"><Configuration id="0" Name="Default" Type="ConfigurationManager" Material="` + label.String() + `"/></Keywords>`
	return a.add("swXmlContents/KeyWords", []byte(keys))
}

func writeSWPart(parent context.Context, step, dst string, style cad.ProductStyle) error {
	exe, err := solidWorksReader()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "opensolid-partition-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = createPartFile(filepath.Join(dir, "input.step"), func(w io.Writer) error { return copyPartFile(contextWriter{parent, w}, step) }); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--write-partition")
	configureWorker(cmd)
	cmd.Dir = dir
	var log errorLog
	cmd.Stderr = &log
	if err = cmd.Run(); err != nil {
		if parent.Err() != nil {
			return parent.Err()
		}
		if ctx.Err() != nil {
			return fmt.Errorf("SLDPRT 写入超时")
		}
		return fmt.Errorf("无法生成 SLDPRT 实体分区：%v %s", err, strings.TrimSpace(log.String()))
	}
	raw, err := os.ReadFile(filepath.Join(dir, "partition.bin"))
	if err != nil {
		return err
	}
	partition, err := swPartition(parent, raw)
	if err != nil {
		return err
	}
	if err := parent.Err(); err != nil {
		return err
	}
	var a swArchive
	if err = a.addContext(parent, "Contents/Config-0-Partition", partition); err != nil {
		return err
	}
	if err = a.partConfiguration(style); err != nil {
		return err
	}
	if err = a.properties([2]string{"SW-Configuration Name", "Default"}, [2]string{"SW-Author", "openSolid"}); err != nil {
		return err
	}
	return a.save(dst)
}
