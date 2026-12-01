package geo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"owncore.ping/internal/model"
)

const maxMMDBSizeBytes = 200 << 20 // 200 MiB safety cap

// DownloadProgress reports incremental progress during offline MMDB mirror downloads.
type DownloadProgress struct {
	Phase       string  `json:"phase"`
	CurrentItem string  `json:"currentItem"`
	Percent     float64 `json:"percent"`
	Message     string  `json:"message"`
}

var defaultCountryMirrors = []string{
	"https://github.com/MetaCubeX/meta-rules-dat/releases/latest/download/country.mmdb",
	"https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/country.mmdb",
	"https://github.com/P3TERX/GeoLite.mmdb/raw/download/GeoLite2-Country.mmdb",
	"https://cdn.jsdelivr.net/gh/P3TERX/GeoLite.mmdb@download/GeoLite2-Country.mmdb",
}

var defaultASNMirrors = []string{
	"https://github.com/P3TERX/GeoLite.mmdb/raw/download/GeoLite2-ASN.mmdb",
	"https://cdn.jsdelivr.net/gh/P3TERX/GeoLite.mmdb@download/GeoLite2-ASN.mmdb",
	"https://github.com/MetaCubeX/meta-rules-dat/releases/latest/download/GeoLite2-ASN.mmdb",
	"https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/GeoLite2-ASN.mmdb",
}

var defaultQQWryMirrors = []string{
	"https://raw.githubusercontent.com/out0fmemory/qqwry.dat/master/qqwry_lastest.dat",
	"https://cdn.jsdelivr.net/gh/out0fmemory/qqwry.dat@master/qqwry_lastest.dat",
	"https://fastly.jsdelivr.net/gh/out0fmemory/qqwry.dat@master/qqwry_lastest.dat",
	"https://github.com/metowolf/qqwry.dat/releases/latest/download/qqwry.dat",
	"https://cdn.jsdelivr.net/gh/metowolf/qqwry.dat@latest/qqwry.dat",
}

// DownloadDatabases downloads open-source country.mmdb, GeoLite2-ASN.mmdb, and qqwry.dat atomically
// using multi-mirror fallback, validates each file before replacement, and reloads the resolver.
func (r *Resolver) DownloadDatabases(ctx context.Context, onProgress func(DownloadProgress)) (model.GeoDBStatus, error) {
	return r.DownloadDatabase(ctx, "all", onProgress)
}

// DownloadDatabase downloads "all", "country", "asn", or "qqwry" database files atomically with mirror fallback.
func (r *Resolver) DownloadDatabase(ctx context.Context, target string, onProgress func(DownloadProgress)) (model.GeoDBStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	target = strings.ToLower(strings.TrimSpace(target))
	if target == "" {
		target = "all"
	}
	if target != "all" && target != "country" && target != "asn" && target != "qqwry" {
		return r.Status(), fmt.Errorf("invalid download target %q: must be \"all\", \"country\", \"asn\", or \"qqwry\"", target)
	}
	if err := os.MkdirAll(r.geoDir, 0o755); err != nil {
		return r.Status(), fmt.Errorf("create geo directory %s: %w", r.geoDir, err)
	}

	wantCountry := target == "all" || target == "country"
	wantASN := target == "all" || target == "asn"
	wantQQWry := target == "all" || target == "qqwry"

	totalItems := 0
	if wantCountry {
		totalItems++
	}
	if wantASN {
		totalItems++
	}
	if wantQQWry {
		totalItems++
	}
	spanPct := 90.0 / float64(totalItems)
	itemIdx := 0

	emit := func(percent float64, item, msg string) {
		if onProgress == nil {
			return
		}
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		onProgress(DownloadProgress{
			Phase:       "running",
			CurrentItem: item,
			Percent:     percent,
			Message:     msg,
		})
	}

	var countryErr, asnErr, qqwryErr error
	if wantCountry {
		basePct := 5.0 + float64(itemIdx)*spanPct
		itemIdx++
		emit(basePct, defaultCountryFile, "准备下载 Country GeoIP 数据库...")
		countryDest := r.targetCountryPath()
		countryErr = r.downloadWithMirrors(ctx, "country", r.countryMirrors, countryDest, func(frac float64, msg string) {
			emit(basePct+frac*spanPct, defaultCountryFile, msg)
		})
		if countryErr != nil {
			if errors.Is(countryErr, context.Canceled) || errors.Is(countryErr, context.DeadlineExceeded) {
				return r.Status(), countryErr
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return r.Status(), err
	}

	if wantASN {
		basePct := 5.0 + float64(itemIdx)*spanPct
		itemIdx++
		emit(basePct, defaultASNFile, "准备下载 GeoLite2-ASN 数据库...")
		asnDest := r.targetASNPath()
		asnErr = r.downloadWithMirrors(ctx, "asn", r.asnMirrors, asnDest, func(frac float64, msg string) {
			emit(basePct+frac*spanPct, defaultASNFile, msg)
		})
		if asnErr != nil {
			if errors.Is(asnErr, context.Canceled) || errors.Is(asnErr, context.DeadlineExceeded) {
				return r.Status(), asnErr
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return r.Status(), err
	}

	if wantQQWry {
		basePct := 5.0 + float64(itemIdx)*spanPct
		itemIdx++
		emit(basePct, defaultQQWryFile, "准备下载纯真国内 IP 数据库 (qqwry.dat)...")
		qqwryDest := r.targetQQWryPath()
		qqwryErr = r.downloadWithMirrors(ctx, "qqwry", r.qqwryMirrors, qqwryDest, func(frac float64, msg string) {
			emit(basePct+frac*spanPct, defaultQQWryFile, msg)
		})
		if qqwryErr != nil {
			if errors.Is(qqwryErr, context.Canceled) || errors.Is(qqwryErr, context.DeadlineExceeded) {
				return r.Status(), qqwryErr
			}
		}
	}

	emit(98, "reload", "正在重新加载离线 GeoIP / ASN / 纯真 IP 数据库...")
	_ = r.Reload()
	status := r.Status()

	var errParts []string
	if countryErr != nil {
		errParts = append(errParts, fmt.Sprintf("country.mmdb: %v", countryErr))
	}
	if asnErr != nil {
		errParts = append(errParts, fmt.Sprintf("GeoLite2-ASN.mmdb: %v", asnErr))
	}
	if qqwryErr != nil {
		errParts = append(errParts, fmt.Sprintf("qqwry.dat: %v", qqwryErr))
	}
	if len(errParts) > 0 {
		return status, fmt.Errorf("download geo databases failed: %s", strings.Join(errParts, "; "))
	}

	emit(100, "done", "离线 GeoIP / ASN / 纯真 IP 数据库下载并校验完成")
	return status, nil
}

// ImportDatabase validates a local .mmdb or qqwry.dat file, copies it atomically
// into geoDir, and reloads the resolver.
func (r *Resolver) ImportDatabase(kind string, filePath string) (model.GeoDBStatus, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "country" && kind != "asn" && kind != "qqwry" {
		return r.Status(), fmt.Errorf("invalid database kind %q: must be \"country\", \"asn\", or \"qqwry\"", kind)
	}
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return r.Status(), errors.New("file path is required")
	}

	// Validate the source file first before staging or overwriting.
	if err := validateDatabaseFile(kind, filePath); err != nil {
		return r.Status(), fmt.Errorf("invalid %s database file: %w", kind, err)
	}

	destPath := r.targetPathForKind(kind)
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return r.Status(), fmt.Errorf("create geo directory: %w", err)
	}

	absSrc, errSrc := filepath.Abs(filePath)
	absDst, errDst := filepath.Abs(destPath)
	if errSrc == nil && errDst == nil && strings.EqualFold(absSrc, absDst) {
		if err := r.Reload(); err != nil {
			return r.Status(), err
		}
		return r.Status(), nil
	}

	in, err := os.Open(filePath)
	if err != nil {
		return r.Status(), fmt.Errorf("open %s database file: %w", kind, err)
	}
	defer in.Close()

	return r.ImportDatabaseReader(kind, in)
}

// ImportDatabaseReader streams an uploaded .mmdb or qqwry.dat file into a temporary file in geoDir,
// validates it, atomically swaps it into place, and hot-reloads.
func (r *Resolver) ImportDatabaseReader(kind string, src io.Reader) (model.GeoDBStatus, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind != "country" && kind != "asn" && kind != "qqwry" {
		return r.Status(), fmt.Errorf("invalid database kind %q: must be \"country\", \"asn\", or \"qqwry\"", kind)
	}
	if src == nil {
		return r.Status(), errors.New("reader is required")
	}

	destPath := r.targetPathForKind(kind)
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return r.Status(), fmt.Errorf("create geo directory: %w", err)
	}

	tmpPath, err := writeReaderToTempFile(src, filepath.Dir(destPath), filepath.Base(destPath))
	if err != nil {
		return r.Status(), fmt.Errorf("stage %s database file: %w", kind, err)
	}
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := validateDatabaseFile(kind, tmpPath); err != nil {
		return r.Status(), fmt.Errorf("invalid %s database file: %w", kind, err)
	}

	if err := r.atomicReplaceDBFile(kind, tmpPath, destPath); err != nil {
		return r.Status(), err
	}
	tmpPath = "" // moved cleanly

	if err := r.Reload(); err != nil {
		return r.Status(), err
	}
	return r.Status(), nil
}

func (r *Resolver) targetPathForKind(kind string) string {
	switch kind {
	case "asn":
		return r.targetASNPath()
	case "qqwry":
		return r.targetQQWryPath()
	default:
		return r.targetCountryPath()
	}
}

func validateDatabaseFile(kind, path string) error {
	if kind == "qqwry" {
		return ValidateQQWryFile(path)
	}
	return validateMMDBFile(path)
}

func (r *Resolver) downloadWithMirrors(
	ctx context.Context,
	kind string,
	mirrors []string,
	destPath string,
	onStep func(frac float64, msg string),
) error {
	if len(mirrors) == 0 {
		return fmt.Errorf("no mirrors configured for %s", kind)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}

	var errs []string
	for idx, rawURL := range mirrors {
		if err := ctx.Err(); err != nil {
			return err
		}
		if onStep != nil {
			onStep(0, fmt.Sprintf("正在从镜像 (%d/%d) 下载 %s...", idx+1, len(mirrors), filepath.Base(destPath)))
		}
		tmpPath, err := r.downloadSingleMirror(ctx, rawURL, filepath.Dir(destPath), filepath.Base(destPath), func(frac float64) {
			if onStep != nil {
				onStep(frac*0.9, fmt.Sprintf("下载 %s (%d%%) [镜像 %d/%d]", filepath.Base(destPath), int(frac*100), idx+1, len(mirrors)))
			}
		})
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			errs = append(errs, fmt.Sprintf("%s: %v", rawURL, err))
			continue
		}

		if onStep != nil {
			onStep(0.95, fmt.Sprintf("校验 %s 完整性...", filepath.Base(destPath)))
		}
		if err := validateDatabaseFile(kind, tmpPath); err != nil {
			_ = os.Remove(tmpPath)
			errs = append(errs, fmt.Sprintf("%s: invalid %s database: %v", rawURL, kind, err))
			continue
		}

		if err := r.atomicReplaceDBFile(kind, tmpPath, destPath); err != nil {
			_ = os.Remove(tmpPath)
			return err
		}
		if onStep != nil {
			onStep(1.0, fmt.Sprintf("%s 下载并校验成功", filepath.Base(destPath)))
		}
		return nil
	}

	return fmt.Errorf("all mirrors failed for %s: %s", kind, strings.Join(errs, " | "))
}

func (r *Resolver) downloadSingleMirror(
	ctx context.Context,
	rawURL string,
	dir string,
	baseName string,
	onProgress func(frac float64),
) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "OwnCore.Ping/1.0")

	client := r.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp(dir, baseName+".*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	total := resp.ContentLength
	buf := make([]byte, 32*1024)
	var written int64
	lastBucket := -1

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxMMDBSizeBytes {
				return "", fmt.Errorf("file exceeds max size %d bytes", maxMMDBSizeBytes)
			}
			if _, wErr := tmpFile.Write(buf[:n]); wErr != nil {
				return "", wErr
			}
			if onProgress != nil && total > 0 {
				frac := float64(written) / float64(total)
				if frac > 1 {
					frac = 1
				}
				bucket := int(frac * 20)
				if bucket != lastBucket {
					lastBucket = bucket
					onProgress(frac)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}

	if written == 0 {
		return "", errors.New("empty response body")
	}
	if err := tmpFile.Sync(); err != nil {
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		return "", err
	}
	cleanup = false
	return tmpPath, nil
}

// atomicReplaceDBFile safely releases any Windows mmap lock on destPath before renaming tmpPath into place.
func (r *Resolver) atomicReplaceDBFile(kind, tmpPath, destPath string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if kind == "country" && r.countryReader != nil {
		_ = r.countryReader.Close()
		r.countryReader = nil
	} else if kind == "asn" && r.asnReader != nil {
		_ = r.asnReader.Close()
		r.asnReader = nil
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		backupPath := destPath + ".bak"
		_ = os.Remove(backupPath)
		hasBackup := false
		if _, statErr := os.Stat(destPath); statErr == nil {
			if bErr := os.Rename(destPath, backupPath); bErr == nil {
				hasBackup = true
			} else {
				_ = os.Remove(destPath)
			}
		}
		if err2 := os.Rename(tmpPath, destPath); err2 != nil {
			if hasBackup {
				_ = os.Rename(backupPath, destPath)
			}
			return fmt.Errorf("replace %s: %w", destPath, err2)
		}
		if hasBackup {
			_ = os.Remove(backupPath)
		}
	}
	return nil
}

func validateMMDBFile(path string) error {
	reader, _, _, err := openMMDBWithStat(path)
	if err != nil {
		return err
	}
	return reader.Close()
}

func writeReaderToTempFile(src io.Reader, dir, baseName string) (string, error) {
	tmpFile, err := os.CreateTemp(dir, baseName+".*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmpFile.Name()

	n, err := io.Copy(tmpFile, io.LimitReader(src, maxMMDBSizeBytes+1))
	if err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if n == 0 {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", errors.New("empty file")
	}
	if n > maxMMDBSizeBytes {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("file exceeds max size %d bytes", maxMMDBSizeBytes)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return tmpPath, nil
}
