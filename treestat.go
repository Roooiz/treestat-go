package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type ExtInfo struct {
	Count int
	Size  int64
}

type Config struct {
	ShowSizes      bool
	ShowExtStats   bool
	MaxDepth       int
	IgnorePatterns []string
}

type TreePrinter struct {
	cfg    Config
	out    io.Writer
	errOut io.Writer

	extStats     map[string]*ExtInfo
	allFilesSize int64
	totalDirs    int
	totalFiles   int
}

func NewTreePrinter(cfg Config, out, errOut io.Writer) *TreePrinter {
	if out == nil {
		out = io.Discard
	}
	if errOut == nil {
		errOut = io.Discard
	}

	patterns := make([]string, 0, len(cfg.IgnorePatterns))
	for _, ign := range cfg.IgnorePatterns {
		trimmed := strings.TrimSpace(ign)
		if trimmed != "" {
			patterns = append(patterns, trimmed)
		}
	}

	cleanedCfg := cfg
	cleanedCfg.IgnorePatterns = patterns

	return &TreePrinter{
		cfg:      cleanedCfg,
		out:      out,
		errOut:   errOut,
		extStats: make(map[string]*ExtInfo),
	}
}

func (tp *TreePrinter) isIgnored(name string) bool {
	for _, pattern := range tp.cfg.IgnorePatterns {
		matched, err := filepath.Match(pattern, name)
		if err != nil {
			if pattern == name {
				return true
			}
			continue
		}
		if matched {
			return true
		}
	}
	return false
}

func (tp *TreePrinter) recordExtStat(name string, size int64) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		return
	}
	stat, ok := tp.extStats[ext]
	if !ok {
		stat = &ExtInfo{}
		tp.extStats[ext] = stat
	}
	stat.Count++
	stat.Size += size
}

func (tp *TreePrinter) readFilteredEntries(path string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	filtered := make([]fs.DirEntry, 0, len(entries))
	for _, e := range entries {
		if tp.isIgnored(e.Name()) {
			continue
		}
		filtered = append(filtered, e)
	}

	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Name() < filtered[j].Name()
	})
	return filtered, nil
}

func (tp *TreePrinter) subtreeSize(path string) int64 {
	entries, err := tp.readFilteredEntries(path)
	if err != nil {
		fmt.Fprintf(tp.errOut, "предупреждение: не удалось прочитать %s: %v\n", path, err)
		return 0
	}

	var total int64
	for _, entry := range entries {
		fullPath := filepath.Join(path, entry.Name())
		if entry.IsDir() {
			total += tp.subtreeSize(fullPath)
			continue
		}
		info, err := entry.Info()
		if err != nil {
			fmt.Fprintf(tp.errOut, "предупреждение: не удалось получить размер %s: %v\n", fullPath, err)
			continue
		}
		total += info.Size()
	}
	return total
}

func (tp *TreePrinter) Print(root string) error {
	if _, err := fmt.Fprintln(tp.out, root); err != nil {
		return err
	}
	if err := tp.walk(root, "", 1); err != nil {
		return err
	}
	tp.printSummary()
	return nil
}

func (tp *TreePrinter) walk(path, prefix string, depth int) error {
	if tp.cfg.MaxDepth > 0 && depth > tp.cfg.MaxDepth {
		return nil
	}

	entries, err := tp.readFilteredEntries(path)
	if err != nil {
		fmt.Fprintf(tp.errOut, "предупреждение: не удалось прочитать %s: %v\n", path, err)
		return nil
	}

	for i, entry := range entries {
		isLast := i == len(entries)-1
		connector := "├── "
		nextPrefix := prefix + "│   "
		if isLast {
			connector = "└── "
			nextPrefix = prefix + "    "
		}

		name := entry.Name()
		fullPath := filepath.Join(path, name)

		if entry.IsDir() {
			tp.totalDirs++
			sizeStr := ""
			if tp.cfg.ShowSizes {
				sizeStr = fmt.Sprintf(" (%s)", formatSize(tp.subtreeSize(fullPath)))
			}
			if _, err := fmt.Fprintf(tp.out, "%s%s%s%s\n", prefix, connector, name, sizeStr); err != nil {
				return err
			}
			if err := tp.walk(fullPath, nextPrefix, depth+1); err != nil {
				return err
			}
			continue
		}

		info, err := entry.Info()
		if err != nil {
			fmt.Fprintf(tp.errOut, "предупреждение: не удалось получить метаданные %s: %v\n", fullPath, err)
			continue
		}

		fileBytes := info.Size()
		tp.totalFiles++
		tp.allFilesSize += fileBytes

		if tp.cfg.ShowExtStats {
			tp.recordExtStat(name, fileBytes)
		}

		sizeStr := ""
		if tp.cfg.ShowSizes {
			sizeStr = fmt.Sprintf(" (%s)", formatSize(fileBytes))
		}
		if _, err := fmt.Fprintf(tp.out, "%s%s%s%s\n", prefix, connector, name, sizeStr); err != nil {
			return err
		}
	}

	return nil
}

func (tp *TreePrinter) printSummary() {
	if tp.cfg.ShowExtStats {
		fmt.Fprintln(tp.out, "\nextension            count             size")

		type extStat struct {
			Ext   string
			Count int
			Size  int64
		}
		stats := make([]extStat, 0, len(tp.extStats))
		for ext, st := range tp.extStats {
			stats = append(stats, extStat{Ext: ext, Count: st.Count, Size: st.Size})
		}
		sort.Slice(stats, func(i, j int) bool {
			if stats[i].Count == stats[j].Count {
				return stats[i].Ext < stats[j].Ext
			}
			return stats[i].Count > stats[j].Count
		})

		for _, s := range stats {
			fmt.Fprintf(tp.out, "%-20s %2d files %12s\n", s.Ext, s.Count, formatSize(s.Size))
		}
	}

	fmt.Fprintf(tp.out, "\n%d directories, %d files", tp.totalDirs, tp.totalFiles)
	if tp.cfg.ShowExtStats {
		fmt.Fprintf(tp.out, ", %s", formatSize(tp.allFilesSize))
	}
	fmt.Fprintln(tp.out)
}

func formatSize(size int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)

	switch {
	case size >= GB:
		return fmt.Sprintf("%.2fG", float64(size)/GB)
	case size >= MB:
		return fmt.Sprintf("%.2fM", float64(size)/MB)
	case size >= KB:
		return fmt.Sprintf("%.2fK", float64(size)/KB)
	default:
		return fmt.Sprintf("%dB", size)
	}
}

// expandShortFlags разворачивает связки коротких флагов вроде "-he" в "-h", "-e"
// и корректно обрабатывает флаги со значением ("L", "i").
func expandShortFlags(args []string, boolFlags, valueFlags map[rune]bool) []string {
	var out []string
	afterDoubleDash := false

	for _, arg := range args {
		if afterDoubleDash {
			out = append(out, arg)
			continue
		}
		if arg == "--" {
			afterDoubleDash = true
			out = append(out, arg)
			continue
		}
		if !strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "--") || len(arg) <= 2 {
			out = append(out, arg)
			continue
		}

		body := arg[1:]
		// Не трогаем отрицательные числа вида "-10"
		if unicode.IsDigit(rune(body[0])) {
			out = append(out, arg)
			continue
		}

		runes := []rune(body)
		for i, ch := range runes {
			switch {
			case boolFlags[ch]:
				out = append(out, "-"+string(ch))
			case valueFlags[ch]:
				out = append(out, "-"+string(ch))
				if i+1 < len(runes) {
					out = append(out, string(runes[i+1:]))
				}
				goto nextArg
			default:
				// Неизвестный символ — передаём остаток как есть, чтобы flag вывел понятную ошибку
				out = append(out, "-"+string(runes[i:]))
				goto nextArg
			}
		}
	nextArg:
	}

	return out
}

func run(args []string, stdout, stderr io.Writer) int {
	fsFlag := flag.NewFlagSet("treestat", flag.ContinueOnError)
	fsFlag.SetOutput(stderr)

	showSizes := fsFlag.Bool("h", false, "Показывать размеры файлов и директорий")
	showExtStats := fsFlag.Bool("e", false, "Показывать статистику по расширениям")
	maxDepth := fsFlag.Int("L", 0, "Максимальная глубина отображения дерева (0 — без ограничения)")
	ignoreStr := fsFlag.String("i", "", "Игнорировать указанные файлы/папки или glob-шаблоны (через запятую)")

	normalizedArgs := expandShortFlags(
		args,
		map[rune]bool{'h': true, 'e': true},
		map[rune]bool{'L': true, 'i': true},
	)

	if err := fsFlag.Parse(normalizedArgs); err != nil {
		return 2
	}

	var ignoreList []string
	if *ignoreStr != "" {
		ignoreList = strings.Split(*ignoreStr, ",")
	}

	targetDir := "."
	if rest := fsFlag.Args(); len(rest) > 0 {
		targetDir = rest[0]
	}

	info, err := os.Stat(targetDir)
	if err != nil {
		fmt.Fprintf(stderr, "Ошибка: %v\n", err)
		return 1
	}
	if !info.IsDir() {
		fmt.Fprintf(stderr, "Ошибка: %s не является директорией\n", targetDir)
		return 1
	}

	tp := NewTreePrinter(Config{
		ShowSizes:      *showSizes,
		ShowExtStats:   *showExtStats,
		MaxDepth:       *maxDepth,
		IgnorePatterns: ignoreList,
	}, stdout, stderr)

	if err := tp.Print(targetDir); err != nil {
		fmt.Fprintf(stderr, "Ошибка при выводе дерева: %v\n", err)
		return 1
	}

	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
