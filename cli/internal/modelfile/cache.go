package modelfile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// cacheVersion 是缓存文件值的版本（§3.5 的 `"v": 1`）。
// 读不认识的版本 → 当作未命中（不是报错）：版本升级只该让缓存失效、重算一遍。
const cacheVersion = 1

// cacheKeyPrefix 是缓存键规范串的第一行（§3.5，逐字节冻结）。
// 它同时是"换了键算法就得整体失效"的开关：改算法必须改这个前缀。
const cacheKeyPrefix = "idx-cache-v1"

// Key 是 §5.4 的缓存键：规范串的 sha256 十六进制（§3.5 逐字节冻结）。
//
// 规范串 = "idx-cache-v1\n" + contentSHA256 + "\n" + promptVersion + "\n" +
// modelName + "\n" + strconv.Itoa(attempt) + "\n"
//
// **attempt 必须在键里**（§6 G3 第 1 步的 ⚠️）：`temperature=0` 也不保证跨运行确定
// （§5.4 实测 S 跑 5 次得 4 个版本），而"带失败反馈重写一次"与首次生成是同内容同模型——
// attempt 不进键，重写就会命中那份**没通过闸门的**产物，整步变成空操作。
func Key(contentSHA256, promptVersion, modelName string, attempt int) string {
	var b strings.Builder
	b.WriteString(cacheKeyPrefix)
	b.WriteByte('\n')
	b.WriteString(contentSHA256)
	b.WriteByte('\n')
	b.WriteString(promptVersion)
	b.WriteByte('\n')
	b.WriteString(modelName)
	b.WriteByte('\n')
	b.WriteString(strconv.Itoa(attempt))
	b.WriteByte('\n')

	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// cacheEntry 是缓存文件的完整值（G12 收口，D33 / §3.5）。
//
// 文件名是哈希，所以**值里必须能看出这份产物是为哪个输入算的**——
// 否则缓存没法调试（分不清是哪次 prompt/模型产生的），也没法安全清理。
type cacheEntry struct {
	V             int    `json:"v"`
	Key           string `json:"key"` // 与文件名同（不含 .json）
	ContentSHA256 string `json:"content_sha256"`
	Prompt        string `json:"prompt"`
	Model         string `json:"model"`
	Attempt       int    `json:"attempt"`
	Text          string `json:"text"` // 模型**原始输出**（未过闸门的原文）
}

// Cache 是内容寻址缓存（§5.4：不是优化，是正确性必需）。
//
// 它没有内存状态：每次 Get/Put 都直接落盘。理由是这个缓存**跨进程**才有意义
// （`idx sync` 跑一次就退出，R5 明确不做常驻进程），进程内缓存省不下什么。
type Cache struct{ dir string }

// OpenCache 打开（必要时创建）缓存目录。
//
// 目录 `0700`（D33）：缓存里存的是源码派生的产物，而 `~/.cache` 在多用户机器上
// 通常是可列举的——不收紧就等于把别人的代码内容摊开。
func OpenCache(dir string) (*Cache, error) {
	if dir == "" {
		return nil, errors.New(`缓存目录为空（§2.2 的默认值是 "~/.cache/idx"）`)
	}
	expanded, err := expandHome(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(expanded, 0o700); err != nil {
		return nil, fmt.Errorf("创建缓存目录 %s 失败: %w", expanded, err)
	}
	return &Cache{dir: expanded}, nil
}

// expandHome 展开开头的 `~`。
//
// 为什么在这一层展开：§2.2 的 config.toml 默认值就是**字面量** `"~/.cache/idx"`，
// 不展开就会在当前目录下建一个名字叫 `~` 的目录——一个只在跑过一次之后才发现的坑。
// 只认 `~` 与 `~/`（不认 `~user`）：那是 shell 的语法，不是本项目的契约，
// 猜错了反而更糟；`~user/...` 原样交给文件系统报错。
func expandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("无法展开路径 %q 里的 `~`：取不到用户主目录: %w", p, err)
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, p[2:]), nil
}

// path 返回某个键对应的缓存文件路径。
//
// 键的形状由 validKey 保证（64 位小写十六进制），所以这里不可能出现分隔符与 `..`——
// 但校验不放在这里：它是**信任边界**，必须发生在拿键去碰文件系统的地方。
func (c *Cache) path(key string) string {
	return filepath.Join(c.dir, key+".json")
}

// validKey 判断键是不是本包规定的形状（64 位小写十六进制）。
//
// 校验的理由不是洁癖：键会被直接拼进文件路径，一个含 `../` 或 `/` 的键
// 就是一次路径穿越（缓存目录之外任意写）。而键的唯一合法来源是 Key()。
func validKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') {
			continue
		}
		return false
	}
	return true
}

// Get 取缓存文本。
//
// 任何异常都当作**未命中**，而不是错误：缓存损坏只能变慢，不能改变结论
// （§3.2 的同一判据）。具体地，下面每一种都算未命中：
//
//	文件不存在 / 读不了（权限、目录被删）
//	JSON 非法或截断（写一半、被手工改坏、磁盘故障）
//	v 不是本版本（未来格式，不能猜着读）
//	key 字段与文件名不符（写错位置或被改过）
//	text 为空（空正文是 §5.2 的已知失败模式，缓存它等于把失败冻结下来）
func (c *Cache) Get(key string) (string, bool) {
	if c == nil || !validKey(key) {
		return "", false
	}
	raw, err := os.ReadFile(c.path(key))
	if err != nil {
		return "", false
	}
	var e cacheEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		return "", false
	}
	if e.V != cacheVersion || e.Key != key || e.Text == "" {
		return "", false
	}
	return e.Text, true
}

// Put 写一条缓存记录。
//
// 与 Generator 内部那条写入路径共用同一份格式（putEntry）；差别只有一个：
// Put 的签名只有 (key, text)，而 content_sha256 / prompt / model / attempt 这些分量
// **在键里已经被哈希掉了、不可反推**，所以它们留空。真正完整的值由 Generator 写
// （它同时知道全部分量）——G12 要求的"值里能看出这份产物是为哪个输入算的"由那条路径保证。
//
// 写失败**上抛**，不吞：§5.4 说缓存是正确性必需（没有它，同一提交重跑会得到不同的 S），
// 吞掉失败就等于承诺"下次重跑结果一样"而事实相反。
func (c *Cache) Put(key, text string) error {
	return c.putEntry(cacheEntry{V: cacheVersion, Key: key, Text: text})
}

// putEntry 是唯一的落盘路径：tmp + rename 原子写（D33）。
//
// 原子写不是洁癖：半截 JSON 会被 Get 当成损坏（只变慢），但如果直接覆盖写、
// 进程在写一半时被杀，磁盘上留下的就是一份**语法上看着还行**的截断文件——
// 那是最难查的一类问题。
func (c *Cache) putEntry(e cacheEntry) error {
	if c == nil {
		return errors.New("缓存未打开")
	}
	if !validKey(e.Key) {
		return fmt.Errorf("非法缓存键 %q：必须是 64 位小写十六进制（Key() 的输出）", e.Key)
	}
	if e.Text == "" {
		return fmt.Errorf("拒绝写入空文本的缓存条目 %s：空正文是 §5.2 的已知失败模式，缓存它等于把失败冻结下来", e.Key)
	}
	if e.V == 0 {
		e.V = cacheVersion
	}

	// 带缩进：D33 的理由就是"缓存没法调试"，可读的值让每一条都能肉眼核对。
	raw, err := json.MarshalIndent(e, "", "  ")
	// ponytail: 该分支不可达（字段只有 string/int）——覆盖率账单在这里；
	// 保留是因为字段类型一变，吞掉 error 就会写出半截缓存值。升级时机 = 值里出现 map/自定义 Marshaler。
	if err != nil {
		return fmt.Errorf("序列化缓存条目失败: %w", err)
	}
	raw = append(raw, '\n')

	path := c.path(e.Key)
	tmp, err := os.CreateTemp(c.dir, e.Key+".tmp*")
	if err != nil {
		return fmt.Errorf("创建缓存临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	// rename 成功后 tmpName 已不存在（Remove 得到 ENOENT，被忽略）；
	// 中途任何失败都靠它清场，缓存目录里不留半截文件。
	defer os.Remove(tmpName)

	// ponytail: 下面三个 io 错误分支需要真实磁盘故障（ENOSPC / EIO / EROFS）才能触发，
	// 测试不模拟（模拟出来的也不是真故障）。升级时机 = 出现"缓存写失败"的现场报告需要复现。
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("写缓存临时文件失败: %w", err)
	}
	// 先 fsync 再 rename：否则崩溃后可能 rename 出一个**空文件**，
	// 而那正好落在"JSON 截断"的分支上（只变慢，但白跑一次模型）。
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("fsync 缓存临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭缓存临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换缓存文件 %s 失败: %w", path, err)
	}
	return nil
}
