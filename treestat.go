package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ExtInfo struct {
	Count int
	Size  int64
}

type TreePrinter struct {
	showSizes    bool
	showExtStats bool
	ignoreSet    map[string]struct{}

	extStats map[string]*ExtInfo

	totalDirs  int
	totalFiles int
}

func NewTreePrinter(showSizes, showExtStats bool, ignoreList []string) *TreePrinter {
	ignoreSet := make(map[string]struct{}, len(ignoreList))
	for _, ign := range ignoreList {
		ignoreSet[ign] = struct{}{}
	}
	return &TreePrinter{
		showSizes:    showSizes,
		showExtStats: showExtStats,
		ignoreSet:    ignoreSet,
		extStats:     make(map[string]*ExtInfo),
	}
}

func (tp *TreePrinter) isIgnored(name string) bool {
	_, ok := tp.ignoreSet[name]
	return ok
}

// Возвращает размер директории (рекурсивно)
func dirSize(path string) (int64, error) {
	var size int64
	err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			size += info.Size()
		}
		return nil
	})
	return size, err
}

func (tp *TreePrinter) printTree(root string) error {
	fmt.Println("./")
	return tp.walk(root, "", true)
}

// Рекурсивный обход и вывод дерева
func (tp *TreePrinter) walk(path, prefix string, isRoot bool) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}

	// Фильтрация игнорируемых
	filtered := make([]fs.DirEntry, 0, len(entries))
	for _, e := range entries {
		if tp.isIgnored(e.Name()) {
			continue
		}
		filtered = append(filtered, e)
	}

	// Сортировка по имени
	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Name() < filtered[j].Name()
	})

	for i, entry := range filtered {
		isLast := i == len(filtered)-1

		connector := "├── "
		nextPrefix := prefix + "│   "
		if isLast {
			connector = "└── "
			nextPrefix = prefix + "    "
		}

		name := entry.Name()
		displayName := name

		fullPath := filepath.Join(path, name)

		var sizeStr string
		if tp.showSizes {
			var size int64
			if entry.IsDir() {
				size, err = dirSize(fullPath)
				if err != nil {
					return err
				}
			} else {
				info, err := entry.Info()
				if err != nil {
					return err
				}
				size = info.Size()
			}
			sizeStr = fmt.Sprintf(" (%s)", formatSize(size))
		}

		fmt.Printf("%s%s%s%s\n", prefix, connector, displayName, sizeStr)

		if entry.IsDir() {
			tp.totalDirs++
			err := tp.walk(fullPath, nextPrefix, false)
			if err != nil {
				return err
			}
		} else {
			tp.totalFiles++

			if tp.showExtStats {
				ext := strings.ToLower(filepath.Ext(name))
				if ext != "" {
					info, ok := tp.extStats[ext]
					if !ok {
						info = &ExtInfo{}
						tp.extStats[ext] = info
					}
					info.Count++
					info.Size += getFileSize(fullPath)
				}
			}
		}
	}

	return nil
}

func getFileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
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

func main() {
	showSizes := flag.Bool("h", false, "Показывать размеры файлов и директорий")
	showExtStats := flag.Bool("e", false, "Показывать статистику по расширениям")
	ignoreStr := flag.String("i", "", "Игнорировать указанные файлы/папки (через запятую, без пробелов)")

	flag.Parse()

	ignoreList := []string{}
	if *ignoreStr != "" {
		ignoreList = strings.Split(*ignoreStr, ",")
	}

	dir := "."
	args := flag.Args()
	if len(args) > 0 {
		dir = args[0]
	}

	info, err := os.Stat(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка: %v\n", err)
		os.Exit(1)
	}
	if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "Ошибка: %s не является директорией\n", dir)
		os.Exit(1)
	}

	tp := NewTreePrinter(*showSizes, *showExtStats, ignoreList)

	err = tp.printTree(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Ошибка при обходе: %v\n", err)
		os.Exit(1)
	}

	if *showExtStats {
		fmt.Println("\nextension            count             size")

		type extStat struct {
			Ext   string
			Count int
			Size  int64
		}
		var stats []extStat
		for ext, info := range tp.extStats {
			stats = append(stats, extStat{ext, info.Count, info.Size})
		}
		sort.Slice(stats, func(i, j int) bool {
			if stats[i].Count == stats[j].Count {
				return stats[i].Ext < stats[j].Ext
			}
			return stats[i].Count > stats[j].Count
		})

		for _, s := range stats {
			fmt.Printf("%-20s %2d files %12s\n", s.Ext, s.Count, formatSize(s.Size))
		}
	}

	var totalSize int64
	for _, info := range tp.extStats {
		totalSize += info.Size
	}

	fmt.Printf("\n%d directories, %d files", tp.totalDirs, tp.totalFiles)
	if *showExtStats {
		fmt.Printf(", %s", formatSize(totalSize))
	}
	fmt.Println()
}
