package auditmaterial

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const MaxBytes int64 = 256 << 20

// File owns a bounded temporary copy of a submitted file. Close removes it.
type File struct {
	*os.File
	Name   string
	Size   int64
	SHA256 string
}

func (f *File) Close() error {
	defer os.Remove(f.File.Name())
	return f.File.Close()
}

// Receive spools one upload or remote download. Consumers all validate and
// analyze the same bytes rather than re-fetching the material.
func Receive(ctx context.Context, upload io.Reader, filename, link string) (*File, error) {
	if (upload == nil) == (link == "") {
		return nil, fmt.Errorf("请选择一个文件或提供一个下载链接")
	}
	if upload == nil {
		u, err := validateURL(link)
		if err != nil {
			return nil, err
		}
		resp, err := download(ctx, u)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		upload = resp.Body
		filename = path.Base(resp.Request.URL.Path)
	}

	filename = path.Base(strings.ReplaceAll(filename, "\\", "/"))
	if filename == "" || filename == "." || filename == "/" {
		filename = "download"
	}
	f, err := os.CreateTemp("", "hephaestus-material-*")
	if err != nil {
		return nil, err
	}
	m := &File{File: f, Name: filename}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(upload, MaxBytes+1))
	if err == nil && (size == 0 || size > MaxBytes) {
		err = fmt.Errorf("材料文件必须非空且不超过 256 MiB")
	}
	if err != nil {
		_ = m.Close()
		return nil, err
	}
	m.Size, m.SHA256 = size, hex.EncodeToString(hash.Sum(nil))
	return m, nil
}

func validateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Port() != "" && u.Port() != "443") || u.Fragment != "" {
		return nil, fmt.Errorf("下载地址必须是使用标准端口的公开 HTTPS 链接")
	}
	return u, nil
}

func download(ctx context.Context, u *url.URL) (*http.Response, error) {
	transport := &http.Transport{
		DialContext:           publicDial,
		DisableKeepAlives:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 {
			return fmt.Errorf("下载链接重定向过多")
		}
		_, err := validateURL(req.URL.String())
		return err
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载材料失败")
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength > MaxBytes {
		resp.Body.Close()
		return nil, fmt.Errorf("下载材料失败（HTTP %d，文件上限 256 MiB）", resp.StatusCode)
	}
	return resp, nil
}

var reservedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip)) {
		return false
	}
	for _, reserved := range reservedNetworks {
		if reserved.Contains(ip) {
			return false
		}
	}
	return true
}

// Resolve once, then dial the checked IP directly so redirects and DNS changes
// cannot switch the connection to a private address.
func publicDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 8 * time.Second}
	for _, ip := range ips {
		if publicAddress(ip) {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
	}
	return nil, fmt.Errorf("无法连接公开下载地址")
}

// UnpackSource extracts only ordinary source files into an owned staging
// directory. The caller publishes the staging directory after success.
func (m *File) UnpackSource(ctx context.Context, dest string) error {
	return m.unpackZip(ctx, dest, "源码")
}

// UnpackPackage extracts a mobile package (APK or IPA). Both are ZIP archives;
// extraction lets the static agent read whatever the package actually contains
// instead of relying on a hand-written per-format parser.
func (m *File) UnpackPackage(ctx context.Context, dest string) error {
	return m.unpackZip(ctx, dest, "安装包")
}

// MobilePackageKind classifies a mobile package by its archive entries without
// parsing any platform-specific manifest. app is the iOS bundle directory name
// (Payload/<App>.app), used for the default project name.
func (m *File) MobilePackageKind() (kind, app string) {
	z, err := zip.NewReader(m.File, m.Size)
	if err != nil {
		return "", ""
	}
	for _, entry := range z.File {
		name := strings.TrimPrefix(entry.Name, "./")
		if name == "AndroidManifest.xml" {
			return "apk", ""
		}
		parts := strings.Split(name, "/")
		if len(parts) >= 3 && parts[0] == "Payload" && strings.HasSuffix(parts[1], ".app") && parts[2] != "" {
			app = strings.TrimSuffix(parts[1], ".app")
		}
	}
	if app != "" {
		return "ipa", app
	}
	return "", ""
}

func (m *File) unpackZip(ctx context.Context, dest, label string) error {
	z, err := zip.NewReader(m.File, m.Size)
	if err != nil {
		return fmt.Errorf("%s材料必须是有效的 ZIP 文件", label)
	}
	if len(z.File) == 0 || len(z.File) > 20000 {
		return fmt.Errorf("%s ZIP 必须包含 1 至 20000 个条目", label)
	}
	const maxExpanded int64 = 512 << 20
	remaining := maxExpanded
	fileCount := 0
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, entry := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := strings.TrimPrefix(strings.TrimSuffix(entry.Name, "/"), "./")
		if !filepath.IsLocal(name) || path.Clean(name) != name || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("%s ZIP 中包含不安全的路径", label)
		}
		if entry.FileInfo().IsDir() {
			if err := root.MkdirAll(name, 0o700); err != nil {
				return err
			}
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(remaining) {
			return fmt.Errorf("%s ZIP 含有特殊文件或解压后超过 512 MiB", label)
		}
		if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
			return err
		}
		size, err := extractFile(root, name, entry, remaining)
		if err != nil {
			return err
		}
		remaining -= size
		fileCount++
	}
	if fileCount == 0 {
		return fmt.Errorf("%s ZIP 中没有普通文件", label)
	}
	return nil
}

func extractFile(root *os.Root, name string, entry *zip.File, remaining int64) (int64, error) {
	in, err := entry.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o400)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, remaining+1))
	closeErr := out.Close()
	if err != nil {
		return 0, err
	}
	if n > remaining {
		return 0, fmt.Errorf("ZIP 解压后超过 512 MiB")
	}
	return n, closeErr
}
