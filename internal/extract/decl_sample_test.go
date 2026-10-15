package extract

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// 五份**真实形态样料**（不是玩具两行）逐语言断言 Exported 与 Contract。
//
// 期望值全部是**手写的手算字面量**，依据是各语言的声明语法与可见性规则
// （TESTING §1：期望值必须来自独立事实源，不得从实现反推）：
//
//   - Go：Go 语言规范 "Exported identifiers"——首字符大写的标识符才是导出的；
//     A 的形态取自 ARCHITECTURE §4 的示例（`Issue(userID string) (Token, error)`，
//     去 `func`、方法带接收者类型）；
//   - Python：PEP 8 的"前导下划线 = 非公开"约定；`def`/`class` 的形态按原文；
//   - TypeScript：ECMA-262 的 `export` 声明；没有可见性关键字的成员（类的方法）
//     不在 A 里——本包不做类体上下文跟踪，这条限制写在包注释里；
//   - Swift：`private`/`fileprivate` 之外都算（`internal` 也列）——索引的读者是
//     同一个项目的 agent，"模块内可见"就是可见；宁可多列，不可漏列；
//   - Java：JLS §6.6 的访问修饰符；只列显式写了 `public`/`protected` 的声明
//     （包私有成员在真实工程里数量巨大，且与局部变量无法靠行形态区分）。
//
// 每份样料都用 os.ReadFile 读进来，同时验证"输入是 []byte 的任意字节流"。

type sampleCase struct {
	name         string
	file         string
	lang         Lang
	wantExports  []string
	wantContract string
}

func loadSample(t *testing.T, file string) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", file))
	if err != nil {
		t.Fatalf("读样料失败：%v", err)
	}
	return src
}

func TestExported_五语言真实样料(t *testing.T) {
	cases := []sampleCase{
		{
			name: "Go",
			file: "auth/session.go",
			lang: LangGo,
			wantExports: []string{
				`ErrExpired = errors.New("token expired")`,
				"Issue(userID string) (Token, error)",
				"Issuer struct",
				"Issuer.Verify(t string) (Session, error)",
				"Session struct",
				"Token struct",
			},
			wantContract: `ErrExpired = errors.New("token expired"); Token struct; Session struct; Issuer struct; ` +
				`Issue(userID string) (Token, error); Issuer.Verify(t string) (Session, error)`,
		},
		{
			name: "Python",
			file: "auth/client.py",
			lang: LangPython,
			wantExports: []string{
				"DEFAULT_TIMEOUT = 30",
				"async def fetch_all(ids: list[str]) -> list[Order]",
				"class Order",
				"def fetch_order(order_id: str, timeout: int = DEFAULT_TIMEOUT) -> Order",
				"def total(self) -> int",
			},
			wantContract: "DEFAULT_TIMEOUT = 30; class Order; def total(self) -> int; " +
				"def fetch_order(order_id: str, timeout: int = DEFAULT_TIMEOUT) -> Order; " +
				"async def fetch_all(ids: list[str]) -> list[Order]",
		},
		{
			name: "TypeScript",
			file: "web/user_service.ts",
			lang: LangTS,
			wantExports: []string{
				"export async function listUsers(page = 1): Promise<User[]>",
				"export class UserService extends Base implements Service",
				"export const MAX_PAGE = 100",
				"export default function createUserService(repo: Repo): UserService",
				"export interface User",
				"export type UserID = string",
			},
			wantContract: "export interface User; export type UserID = string; export const MAX_PAGE = 100; " +
				"export class UserService extends Base implements Service; " +
				"export default function createUserService(repo: Repo): UserService; " +
				"export async function listUsers(page = 1): Promise<User[]>",
		},
		{
			name: "Swift",
			file: "app/SessionManager.swift",
			lang: LangSwift,
			wantExports: []string{
				"func load(_ id: String) -> Data?",
				"func makeDefaultManager() -> SessionManager",
				"func remove(_ id: String)",
				"public final class SessionManager",
				"public func issue(userID: String) throws -> Token",
				"public init(store: SessionStore)",
				"public let expiresAt: Date",
				"public let value: String",
				"public protocol SessionStore",
				"public struct Token",
				"public var ttl: TimeInterval = 900",
			},
			wantContract: "public final class SessionManager; public var ttl: TimeInterval = 900; " +
				"public init(store: SessionStore); public func issue(userID: String) throws -> Token; " +
				"public protocol SessionStore; func load(_ id: String) -> Data?; func remove(_ id: String); " +
				"public struct Token; public let value: String; public let expiresAt: Date; " +
				"func makeDefaultManager() -> SessionManager",
		},
		{
			name: "Java",
			file: "app/SampleController.java",
			lang: LangJava,
			wantExports: []string{
				"protected boolean canDelete(String id)",
				"public List<Order> list(int page, int size)",
				"public SampleController(OrderService service)",
				"public class SampleController",
				"public static final int MAX_PAGE_SIZE = 100",
				"public void delete(String id, boolean force) throws IllegalStateException",
			},
			wantContract: "public class SampleController; public static final int MAX_PAGE_SIZE = 100; " +
				"public SampleController(OrderService service); public List<Order> list(int page, int size); " +
				"public void delete(String id, boolean force) throws IllegalStateException; " +
				"protected boolean canDelete(String id)",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := loadSample(t, c.file)

			got := Exported(src, c.lang)
			if !reflect.DeepEqual(got, c.wantExports) {
				t.Errorf("Exported\n got: %#v\nwant: %#v", got, c.wantExports)
			}

			if got := Contract(src, c.lang); got != c.wantContract {
				t.Errorf("Contract\n got: %q\nwant: %q", got, c.wantContract)
			}
		})
	}
}

// Contract 的形态契约（§3.2）：按声明出现顺序、`; ` 分隔、无导出 → 空串。
func TestContract_形态(t *testing.T) {
	src := []byte("package a\n\nfunc B() {}\n\nfunc A() {}\n")
	// 出现顺序是 B 再 A：Contract **不排序**（排序会改变可读性），
	// 排序只发生在 Exported 的"集合形态"上。
	if got := Contract(src, LangGo); got != "B(); A()" {
		t.Errorf("Contract = %q, want %q", got, "B(); A()")
	}

	// 无导出（全是未导出声明）→ 空串，不是 "; " 或空项。
	none := []byte("package a\n\nfunc hidden() {}\ntype internal struct{}\n")
	if got := Contract(none, LangGo); got != "" {
		t.Errorf("无导出时 Contract = %q, want \"\"", got)
	}
	if got := Exported(none, LangGo); len(got) != 0 {
		t.Errorf("无导出时 Exported = %v, want 空", got)
	}
}

// 纯函数且稳定：同一输入连算多次字节相同（§3.2），且 Exported 已排序去重。
func TestExported_稳定且有序去重(t *testing.T) {
	src := loadSample(t, "auth/session.go")

	first := Exported(src, LangGo)
	for i := 0; i < 5; i++ {
		if got := Exported(src, LangGo); !reflect.DeepEqual(got, first) {
			t.Fatalf("第 %d 次不稳定：%v != %v", i, got, first)
		}
		if got := Contract(src, LangGo); got != Contract(src, LangGo) {
			t.Fatalf("第 %d 次 Contract 不稳定", i)
		}
	}
	for i := 1; i < len(first); i++ {
		if first[i-1] >= first[i] {
			t.Fatalf("Exported 未排序或未去重：%q 之后是 %q", first[i-1], first[i])
		}
	}
}

// ── M5 · P4：A 的预算（真机实测 A 占索引 84% 体积）────────────────────

// TestContract_预算 钉住 A 的体积预算：超 600 rune 时按**声明边界**截断并标注。
//
// 真机证据：RepoA 上 A 占索引 84%（89,252 字符），单条最长 ≈1,900 ——
// 一份 Swift 库的全部公开符号 + 每个静态属性 + 每个 init 的默认参数。
// 截断必须停在 `; ` 上：切开一条声明会让 A 读起来像"这个符号长这样"。
func TestContract_预算(t *testing.T) {
	// 造 200 条 Go 声明：每条 `func F<i>() int` 约 20 rune → 远超 600。
	var b strings.Builder
	b.WriteString("package p\n\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "func F%03d() int { return %d }\n", i, i)
	}
	got := Contract([]byte(b.String()), LangGo)

	if n := utf8.RuneCountInString(got); n > maxContractRunes {
		t.Errorf("A 的 rune 数 %d 超预算 %d", n, maxContractRunes)
	}
	if !strings.HasSuffix(got, "个声明，见源文件）") {
		t.Errorf("截断必须带标注（否则读者会以为就这些）：%q", got)
	}
	// 边界：每一段都必须是**完整**的声明。抽取层把 Go 声明归一成 `名字(形参) 返回`，
	// 所以逐段断言这个形状——`F001() int` 被切成 `F00` 或 `F001() in` 都会在这里现形。
	body := got[:strings.LastIndex(got, "…（另有")]
	re := regexp.MustCompile(`^F\d{3}\(\) int$`)
	for _, seg := range strings.Split(body, "; ") {
		if seg == "" {
			continue
		}
		if !re.MatchString(seg) {
			t.Errorf("截断切开了声明（每段都应是完整声明）：%q", seg)
		}
	}
}

// TestContract_未超预算时一个字节都不动 是预算的**反面断言**：
// 没有它，一个"总是截断"的实现也能让上面那条通过。
func TestContract_未超预算时一个字节都不动(t *testing.T) {
	src := []byte("package p\n\nfunc A() int { return 1 }\nfunc B() int { return 2 }\n")
	got := Contract(src, LangGo)
	want := "A() int; B() int" // 抽取层把 Go 声明归一成"名字(形参) 返回"
	if got != want {
		t.Fatalf("预算内必须原样输出：got %q want %q", got, want)
	}
	if strings.Contains(got, "另有") {
		t.Errorf("预算内不该出现截断标注：%q", got)
	}
}
