package localcfg

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/HosheaLi/idx/internal/tomlx"
)

// RemoveRepos 从 `<配置目录>/idx/config.toml` 里**原位**删除指定下标的 `[[repo]]` 段。
//
// remove 是 `Config.Repos` 的下标（与文件中段头的出现顺序一致）。返回被删掉的仓库。
//
// # 为什么是"原位删除"而不是"解析后重新序列化"
//
// `config.toml` 是**人写的**：注释、段顺序、缩进、空行都是用户的意图。把结构重新
// 序列化出去，等于让一次"删一个仓库"顺带重排/丢掉所有注释——用户看不出为什么，
// 只会发现自己的配置被工具重写了。所以这里只做"按行删除"，其余字节逐字保留。
//
// # 边界规则（三条，都有测试钉住）
//
//   - 删除范围 = 段头行 → 该段最后一个键所在行（含）。段内注释随之删除。
//   - 紧贴段头之上、且与上一段之间有空行（或位于文件开头）的注释行，视为该段的
//     标题，一并删除；不满足这两个条件时保留（可能属于上一段）。
//   - 段后的空行只在"段前也是空行 / 文件开头"时一并删除，避免留下双空行；
//     段后的注释**一律保留**（它更可能是下一段的标题）。
//
// # 原子写
//
// 先写同目录临时文件再 rename：配置文件写坏比"没删掉"坏得多——后者重跑一次即可，
// 前者会让所有 idx 命令以 exit 2 拒绝运行。保留原文件的权限位。
func RemoveRepos(remove []int) ([]Repo, error) {
	path := Path()
	if path == "" {
		return nil, fmt.Errorf("无法确定配置目录：$%s / $%s / $HOME 都没有设置", envConfigDir, envXDG)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("配置文件不存在：%s（没有仓库清单可删）", path)
		}
		return nil, fmt.Errorf("读取 %s 失败：%w", path, err)
	}

	cfg, err := parse(string(data))
	if err != nil {
		return nil, fmt.Errorf("%s:%w", path, err)
	}

	// 先去重、再校验：同一个下标写两次是"删一次"，不是两条错误。
	seen := make(map[int]bool, len(remove))
	picked := make([]int, 0, len(remove))
	for _, i := range remove {
		if i < 0 || i >= len(cfg.Repos) {
			return nil, fmt.Errorf("仓库下标 %d 越界（清单里共 %d 个仓库）", i, len(cfg.Repos))
		}
		if seen[i] {
			continue
		}
		seen[i] = true
		picked = append(picked, i)
	}
	if len(picked) == 0 {
		return nil, errors.New("没有指定要删除的仓库")
	}

	out, err := removeRepoBlocks(string(data), picked)
	if err != nil {
		return nil, fmt.Errorf("%s:%w", path, err)
	}
	if err := writeAtomic(path, []byte(out)); err != nil {
		return nil, err
	}

	removed := make([]Repo, 0, len(picked))
	for _, i := range picked {
		removed = append(removed, cfg.Repos[i])
	}
	return removed, nil
}

// writeAtomic 用"同目录临时文件 + rename"替换配置文件，并保留原权限位。
func writeAtomic(path string, data []byte) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config.toml.*.tmp")
	if err != nil {
		return fmt.Errorf("配置目录不可写：%w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("写临时配置 %s 失败：%w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("关闭临时配置 %s 失败：%w", tmpName, err)
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("设置 %s 权限失败：%w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("替换 %s 失败：%w", path, err)
	}
	return nil
}

// removeRepoBlocks 是删除的纯函数部分：文本进、文本出，不碰磁盘。
func removeRepoBlocks(text string, remove []int) (string, error) {
	if len(remove) == 0 {
		return text, nil
	}
	doc, err := tomlx.Parse(text)
	if err != nil {
		return "", err
	}

	// starts[i] 是第 i 个 `[[repo]]` 段头的 1-based 行号；顺序与 Config.Repos 一致。
	var starts []int
	lastItem := map[int]int{} // 段实例序号(1-based) → 最后一个键的 1-based 行号
	for _, s := range doc.Sections {
		if s.Name == sectionRepo && s.Array {
			starts = append(starts, s.Line)
		}
	}
	for _, it := range doc.Items {
		if it.Section == sectionRepo && it.Array {
			if it.Line > lastItem[it.ArrayIndex] {
				lastItem[it.ArrayIndex] = it.Line
			}
		}
	}

	lines := strings.Split(text, "\n")
	del := make([]bool, len(lines))
	for _, i := range remove {
		if i < 0 || i >= len(starts) {
			return "", &tomlx.Error{Msg: fmt.Sprintf("仓库下标 %d 越界（共 %d 个 [[repo]] 段）", i, len(starts))}
		}
		lo := starts[i] - 1 // 0-based，删除区间左闭
		hi := lastItem[i+1]
		if hi == 0 {
			return "", &tomlx.Error{Msg: fmt.Sprintf("第 %d 个 [[repo]] 段没有可删除的键", i+1)}
		}

		// 段头之上紧贴的注释行是这一段的小标题：只有它前面是空行/文件开头时才删。
		head := lo
		for head > 0 && isCommentLine(lines[head-1]) {
			head--
		}
		if head < lo && (head == 0 || isBlankLine(lines[head-1])) {
			lo = head
		}

		// 段后的空行：段前为空行/文件开头时一并删掉，避免留下双空行。
		emptyBefore := lo == 0 || isBlankLine(lines[lo-1])
		if emptyBefore {
			for hi < len(lines) && isBlankLine(lines[hi]) {
				hi++
			}
		}

		for x := lo; x < hi; x++ {
			del[x] = true
		}
	}

	result := make([]string, 0, len(lines))
	for i, line := range lines {
		if !del[i] {
			result = append(result, line)
		}
	}
	// 收尾：被删段留下的尾随空行没有意义，统一裁掉（不裁掉会在文件末尾堆空行）。
	for len(result) > 0 && isBlankLine(result[len(result)-1]) {
		result = result[:len(result)-1]
	}
	out := strings.Join(result, "\n")
	if out != "" && strings.HasSuffix(text, "\n") {
		out += "\n"
	}
	return out, nil
}

func isBlankLine(s string) bool   { return strings.TrimSpace(s) == "" }
func isCommentLine(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "#") }
