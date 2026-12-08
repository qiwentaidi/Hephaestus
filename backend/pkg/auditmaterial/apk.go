package auditmaterial

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"

	"github.com/shogo82148/androidbinary"
)

type APKReport struct {
	Name          string         `json:"name"`
	Size          int64          `json:"size"`
	SHA256        string         `json:"sha256"`
	Package       string         `json:"package"`
	Version       string         `json:"version"`
	VersionCode   string         `json:"versionCode"`
	Permissions   []string       `json:"permissions"`
	Configuration []APKSetting   `json:"configuration"`
	Components    []APKComponent `json:"components"`
}

type APKSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type APKComponent struct {
	Type       string `json:"type"`
	Name       string `json:"name"`
	Exported   string `json:"exported"`
	Permission string `json:"permission"`
}

const androidNS = "http://schemas.android.com/apk/res/android"

type apkManifest struct {
	XMLName     xml.Name `xml:"manifest"`
	Package     string   `xml:"package,attr"`
	Version     string   `xml:"http://schemas.android.com/apk/res/android versionName,attr"`
	VersionCode string   `xml:"http://schemas.android.com/apk/res/android versionCode,attr"`
	Children    []struct {
		XMLName    xml.Name
		Attributes []xml.Attr `xml:",any,attr"`
		Children   []struct {
			XMLName    xml.Name
			Attributes []xml.Attr `xml:",any,attr"`
		} `xml:",any"`
	} `xml:",any"`
}

func androidAttr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Space == androidNS && a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// InspectAPK reads the manifest and reports declared metadata. The APK is
// never extracted to disk or installed.
func (m *File) InspectAPK() (APKReport, error) {
	z, err := zip.NewReader(m.File, m.Size)
	if err != nil {
		return APKReport{}, fmt.Errorf("安装包不是有效的 APK")
	}
	var entry *zip.File
	for _, file := range z.File {
		if file.Name == "AndroidManifest.xml" {
			if entry != nil {
				return APKReport{}, fmt.Errorf("APK 包含多个 AndroidManifest.xml")
			}
			entry = file
		}
	}
	const limit = 2 << 20
	if entry == nil || !entry.Mode().IsRegular() || entry.UncompressedSize64 > limit {
		return APKReport{}, fmt.Errorf("APK 缺少有效的 AndroidManifest.xml，或清单超过 2 MiB")
	}
	in, err := entry.Open()
	if err != nil {
		return APKReport{}, err
	}
	defer in.Close()
	data, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(data) > limit {
		return APKReport{}, fmt.Errorf("无法读取 APK 清单")
	}
	manifest, err := decodeManifest(data)
	if err != nil || manifest.Package == "" {
		return APKReport{}, fmt.Errorf("无法解析 APK 清单")
	}
	report := APKReport{
		Name: m.Name, Size: m.Size, SHA256: m.SHA256, Package: manifest.Package,
		Version: manifest.Version, VersionCode: manifest.VersionCode,
		Permissions: []string{}, Configuration: []APKSetting{}, Components: []APKComponent{},
	}
	for _, el := range manifest.Children {
		switch el.XMLName.Local {
		case "uses-permission", "uses-permission-sdk-23":
			if name := androidAttr(el.Attributes, "name"); name != "" {
				report.Permissions = append(report.Permissions, name)
			}
		case "application":
			for _, name := range []string{"debuggable", "allowBackup", "usesCleartextTraffic", "networkSecurityConfig"} {
				report.Configuration = append(report.Configuration, APKSetting{Name: name, Value: androidAttr(el.Attributes, name)})
			}
			for _, child := range el.Children {
				switch child.XMLName.Local {
				case "activity", "activity-alias", "service", "receiver", "provider":
					report.Components = append(report.Components, APKComponent{
						Type: child.XMLName.Local, Name: androidAttr(child.Attributes, "name"),
						Exported: androidAttr(child.Attributes, "exported"), Permission: androidAttr(child.Attributes, "permission"),
					})
				}
			}
		}
	}
	return report, nil
}

func decodeManifest(data []byte) (manifest apkManifest, err error) {
	dataReader := bytes.NewReader(data)
	var reader io.Reader = dataReader
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		if !validBinaryXML(data) {
			return manifest, fmt.Errorf("invalid binary XML bounds")
		}
		defer func() {
			if recover() != nil {
				err = fmt.Errorf("invalid binary manifest")
			}
		}()
		file, parseErr := androidbinary.NewXMLFile(dataReader)
		if parseErr != nil {
			return manifest, parseErr
		}
		reader = file.Reader()
	}
	err = xml.NewDecoder(reader).Decode(&manifest)
	return manifest, err
}

// Validate parser sizes before giving untrusted binary XML to the decoder.
func validBinaryXML(data []byte) bool {
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	if len(data) < 8 || u16(data) != 3 || u16(data[2:]) != 8 || uint64(u32(data[4:])) != uint64(len(data)) {
		return false
	}
	var stringsSeen bool
	var largestString, valueCount int
	for offset := 8; offset < len(data); {
		chunk := data[offset:]
		if len(chunk) < 8 {
			return false
		}
		kind, header, size := u16(chunk), int(u16(chunk[2:])), int(u32(chunk[4:]))
		if header < 8 || size < header || size > len(chunk) {
			return false
		}
		switch kind {
		case 1:
			if header != 28 || stringsSeen {
				return false
			}
			var ok bool
			largestString, ok = boundedStringPool(chunk[:size])
			if !ok {
				return false
			}
			stringsSeen = true
		case 0x102:
			if header != 16 || size < 36 {
				return false
			}
			start, stride, count := int(u16(chunk[24:])), int(u16(chunk[26:])), int(u16(chunk[28:]))
			if start < 20 || stride != 20 || count > 256 || header+start+count*stride > size {
				return false
			}
			valueCount += 3 * count
		}
		valueCount += 4
		offset += size
	}
	// Repeated references can expand a small string pool into a much larger
	// XML document. Budget conservatively before the decoder builds its buffer.
	return stringsSeen && int64(valueCount)*int64(largestString+16) <= 16<<20
}

func boundedStringPool(chunk []byte) (int, bool) {
	u32 := binary.LittleEndian.Uint32
	count, styles := int(u32(chunk[8:])), int(u32(chunk[12:]))
	start := int(u32(chunk[20:]))
	if count > 16384 || styles != 0 || start < 28+4*count || start > len(chunk) {
		return 0, false
	}
	utf8 := u32(chunk[16:])&0x100 != 0
	var totalBytes, largest int
	for i := 0; i < count; i++ {
		offset := start + int(u32(chunk[28+i*4:]))
		if offset > len(chunk)-2 {
			return 0, false
		}
		data := chunk[offset:]
		var length int
		if utf8 {
			pos := 1 + int(data[0]>>7)
			if pos >= len(data) {
				return 0, false
			}
			length = int(data[pos])
			pos++
			if length >= 128 {
				if pos >= len(data) {
					return 0, false
				}
				length = (length&127)<<8 | int(data[pos])
				pos++
			}
			if length >= len(data)-pos {
				return 0, false
			}
		} else {
			units := int(binary.LittleEndian.Uint16(data))
			if units >= 32768 || units > (len(data)-4)/2 {
				return 0, false
			}
			length = 2 * units
		}
		largest = max(largest, length)
		totalBytes += length
		if totalBytes > 4<<20 {
			return 0, false
		}
	}
	return largest, true
}
