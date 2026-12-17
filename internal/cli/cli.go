package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/decodesrc/decodesrc-cli/internal/client"
)

const Version = "1.0.0"

const Banner = `
  ____                     _      ____  ____   ____ 
 |  _ \  ___  ___ ___   __| | ___/ ___||  _ \ / ___|
 | | | |/ _ \/ __/ _ \ / _' |/ _ \___ \| |_) | |    
 | |_| |  __/ (_| (_) | (_| |  __/___) |  _ <| |___ 
 |____/ \___|\___\___/ \__,_|\___|____/|_| \_\\____|
  Official CLI v1.0.0 · https://decodesrc.com
`

type Config struct {
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url,omitempty"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "decodesrc", "config.json"), nil
}

func LoadConfig() Config {
	var cfg Config
	if p, err := configPath(); err == nil {
		if data, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(data, &cfg)
		}
	}
	if v := strings.TrimSpace(os.Getenv("DECODESRC_API_KEY")); v != "" {
		cfg.APIKey = v
	}
	if v := strings.TrimSpace(os.Getenv("DECODESRC_BASE_URL")); v != "" {
		cfg.BaseURL = v
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = client.DefaultBaseURL
	}
	return cfg
}

func SaveConfig(cfg Config) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// Run executes the CLI with the given arguments and returns an exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "decodesrc-cli %s\n", Version)
		return 0
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	case "auth":
		return runAuth(ctx, rest, stdout, stderr)
	case "credits":
		return runCredits(ctx, rest, stdout, stderr)
	case "detect":
		return runDetect(ctx, rest, stdout, stderr)
	case "decode":
		return runDecode(ctx, rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown command %q\n\n", cmd)
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, Banner)
	fmt.Fprintln(w, `Usage:
  decodesrc <command> [flags] [arguments]

Commands:
  auth <api-key>                  Save API key (src_...) and verify connection
  credits                         Show credit balance and active pass quota
  detect <file-or-dir>            Free encoder detection (no credits spent)
  decode <file-or-dir> -o <dir>   Decode encoded PHP files and preserve directory tree
  version                         Print CLI version

Global Environment:
  DECODESRC_API_KEY               API key (overrides saved config)
  DECODESRC_BASE_URL              API base URL (default: https://decodesrc.com)

Run "decodesrc <command> --help" for command-specific flags.`)
}

func runAuth(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("auth", flag.ContinueOnError)
	fs.SetOutput(stderr)
	baseURL := fs.String("base-url", LoadConfig().BaseURL, "DecodeSRC API base URL")
	quiet := fs.Bool("quiet", false, "Suppress banner")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: decodesrc auth [--base-url URL] <src_api_key>")
		return 2
	}
	key := strings.TrimSpace(fs.Arg(0))
	c := client.New(*baseURL, key)
	res, err := c.Credits(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "authentication failed: %v\n", err)
		return 1
	}
	if err := SaveConfig(Config{APIKey: key, BaseURL: *baseURL}); err != nil {
		fmt.Fprintf(stderr, "failed to save config: %v\n", err)
		return 1
	}
	if !*quiet {
		fmt.Fprint(stdout, Banner)
	}
	fmt.Fprintf(stdout, "Authenticated successfully (%s)\n", *baseURL)
	fmt.Fprintf(stdout, "Credits: %d | Pass files left: %d\n", res.Credits, res.PassFilesLeft)
	return 0
}

func runCredits(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg := LoadConfig()
	fs := flag.NewFlagSet("credits", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiKey := fs.String("api-key", cfg.APIKey, "API key")
	baseURL := fs.String("base-url", cfg.BaseURL, "API base URL")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	c := client.New(*baseURL, *apiKey)
	res, err := c.Credits(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(res)
		return 0
	}
	fmt.Fprintf(stdout, "Credits:         %d\n", res.Credits)
	fmt.Fprintf(stdout, "Pass files left: %d\n", res.PassFilesLeft)
	return 0
}

type detectItem struct {
	Path       string `json:"path"`
	Encoder    string `json:"encoder"`
	PHPVersion string `json:"php_version,omitempty"`
	Encoded    bool   `json:"encoded"`
	Supported  bool   `json:"supported"`
	Error      string `json:"error,omitempty"`
}

func runDetect(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg := LoadConfig()
	fs := flag.NewFlagSet("detect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiKey := fs.String("api-key", cfg.APIKey, "API key")
	baseURL := fs.String("base-url", cfg.BaseURL, "API base URL")
	workers := fs.Int("j", 4, "Concurrent requests")
	asJSON := fs.Bool("json", false, "Output JSON")
	quiet := fs.Bool("quiet", false, "Suppress banner")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: decodesrc detect [flags] <file-or-dir>")
		return 2
	}
	target := fs.Arg(0)
	files, root, err := collectPHPFiles(target)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !*asJSON && !*quiet {
		fmt.Fprint(stdout, Banner)
	}

	c := client.New(*baseURL, *apiKey)
	results := make([]detectItem, len(files))
	runPool(len(files), *workers, func(i int) {
		rel := relPath(root, files[i])
		res, err := c.Detect(ctx, files[i])
		if err != nil {
			results[i] = detectItem{Path: rel, Error: err.Error()}
			return
		}
		enc := res.Encoder
		if enc == "" {
			enc = "plain"
		}
		results[i] = detectItem{
			Path:       rel,
			Encoder:    enc,
			PHPVersion: res.PHPVersion,
			Encoded:    res.Encoded,
			Supported:  res.Supported,
		}
	})

	if *asJSON {
		_ = json.NewEncoder(stdout).Encode(results)
		return 0
	}

	encodedCnt := 0
	for _, r := range results {
		if r.Error != "" {
			fmt.Fprintf(stdout, "  [ERR]   %-44s %s\n", r.Path, r.Error)
			continue
		}
		if r.Encoded {
			encodedCnt++
			ver := ""
			if r.PHPVersion != "" {
				ver = " (PHP " + r.PHPVersion + ")"
			}
			fmt.Fprintf(stdout, "  [ENC]   %-44s %s%s\n", r.Path, r.Encoder, ver)
		} else {
			fmt.Fprintf(stdout, "  [PLAIN] %-44s plain PHP\n", r.Path)
		}
	}
	fmt.Fprintf(stdout, "\nScanned: %d files | Encoded: %d | Plain: %d\n", len(results), encodedCnt, len(results)-encodedCnt)
	return 0
}

func runDecode(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cfg := LoadConfig()
	fs := flag.NewFlagSet("decode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiKey := fs.String("api-key", cfg.APIKey, "API key")
	baseURL := fs.String("base-url", cfg.BaseURL, "API base URL")
	outDir := fs.String("o", "", "Output directory (required unless --dry-run)")
	workers := fs.Int("j", 4, "Concurrent workers")
	copyPlain := fs.Bool("copy-plain", true, "Copy unencoded PHP files as-is without spending credits")
	php8 := fs.String("php8", "", "Optional PHP 8 migration target (8.3, 8.4, 8.5)")
	dryRun := fs.Bool("dry-run", false, "Scan and estimate credit usage without decoding")
	quiet := fs.Bool("quiet", false, "Suppress banner")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || (!*dryRun && strings.TrimSpace(*outDir) == "") {
		fmt.Fprintln(stderr, "usage: decodesrc decode -o <out-dir> [-j 4] [--php8 8.4] [--dry-run] <file-or-dir>")
		return 2
	}
	if !*quiet {
		fmt.Fprint(stdout, Banner)
	}

	files, root, err := collectPHPFiles(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	c := client.New(*baseURL, *apiKey)
	creds, err := c.Credits(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "error checking credits: %v\n", err)
		return 1
	}

	var decoded, copied, failed, needDecode atomic.Int64
	var mu sync.Mutex

	runPool(len(files), *workers, func(i int) {
		src := files[i]
		rel := relPath(root, src)
		det, err := c.Detect(ctx, src)
		if err != nil {
			failed.Add(1)
			mu.Lock()
			fmt.Fprintf(stderr, "  [FAIL]  %s (detect: %v)\n", rel, err)
			mu.Unlock()
			return
		}
		if !det.Encoded {
			if !*dryRun && *copyPlain {
				if err := copyFile(src, filepath.Join(*outDir, rel)); err != nil {
					failed.Add(1)
					mu.Lock()
					fmt.Fprintf(stderr, "  [FAIL]  %s (copy: %v)\n", rel, err)
					mu.Unlock()
					return
				}
			}
			copied.Add(1)
			return
		}

		needDecode.Add(1)
		if *dryRun {
			mu.Lock()
			fmt.Fprintf(stdout, "  [PLAN]  %-44s %s\n", rel, det.Encoder)
			mu.Unlock()
			return
		}

		up, err := c.Upload(ctx, src)
		if err != nil || up.ID == "" {
			failed.Add(1)
			mu.Lock()
			fmt.Fprintf(stderr, "  [FAIL]  %s (upload: %v)\n", rel, err)
			mu.Unlock()
			return
		}
		if _, err := c.Decode(ctx, up.ID, ""); err != nil {
			failed.Add(1)
			mu.Lock()
			fmt.Fprintf(stderr, "  [FAIL]  %s (decode: %v)\n", rel, err)
			mu.Unlock()
			return
		}

		var outBytes []byte
		if *php8 != "" {
			if pre, err := c.PHP8Pre(ctx, up.ID, *php8); err == nil && pre.NeedsChanges {
				if err := c.PHP8Run(ctx, up.ID, *php8); err == nil {
					outBytes, _ = c.PHP8Download(ctx, up.ID)
				}
			}
		}
		if len(outBytes) == 0 {
			outBytes, err = c.Download(ctx, up.ID)
			if err != nil {
				failed.Add(1)
				mu.Lock()
				fmt.Fprintf(stderr, "  [FAIL]  %s (download: %v)\n", rel, err)
				mu.Unlock()
				return
			}
		}

		dst := filepath.Join(*outDir, rel)
		if err := writeFileWithDirs(dst, outBytes); err != nil {
			failed.Add(1)
			mu.Lock()
			fmt.Fprintf(stderr, "  [FAIL]  %s (write: %v)\n", rel, err)
			mu.Unlock()
			return
		}
		decoded.Add(1)
		mu.Lock()
		fmt.Fprintf(stdout, "  [OK]    %-44s %s\n", rel, det.Encoder)
		mu.Unlock()
	})

	avail := creds.Credits + creds.PassFilesLeft
	if *dryRun {
		fmt.Fprintf(stdout, "\nDry-run summary: %d files need decoding | Available credits+pass: %d\n", needDecode.Load(), avail)
		if int(needDecode.Load()) > avail {
			fmt.Fprintf(stderr, "warning: insufficient balance (%d needed, %d available)\n", needDecode.Load(), avail)
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "\nSummary: Decoded: %d | Copied plain: %d | Failed: %d\n", decoded.Load(), copied.Load(), failed.Load())
	if failed.Load() > 0 {
		return 1
	}
	return 0
}

func collectPHPFiles(target string) ([]string, string, error) {
	st, err := os.Stat(target)
	if err != nil {
		return nil, "", err
	}
	if !st.IsDir() {
		return []string{target}, filepath.Dir(target), nil
	}
	var out []string
	err = filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".php" || ext == ".inc" {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if len(out) == 0 {
		return nil, "", errors.New("no .php or .inc files found")
	}
	return out, target, nil
}

func relPath(root, full string) string {
	if rel, err := filepath.Rel(root, full); err == nil {
		return rel
	}
	return filepath.Base(full)
}

func runPool(n, workers int, fn func(i int)) {
	if workers < 1 {
		workers = 1
	}
	if workers > n {
		workers = n
	}
	ch := make(chan int, n)
	for i := 0; i < n; i++ {
		ch <- i
	}
	close(ch)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for idx := range ch {
				fn(idx)
			}
		}()
	}
	wg.Wait()
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileWithDirs(dst, data)
}

func writeFileWithDirs(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}
