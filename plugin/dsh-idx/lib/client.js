/**
 * dsh-idx —— client 半边（浏览器）。
 *
 * 手写 bundle：`window.__ModuleLoader__.load({ id, factory })`，只 `require` 平台种子
 * `react`，不需要构建链。
 *
 * 版式：**卡片列表**。容器宽度不可控（设置弹窗会窄到 ~600px），所以卡片内部一律用
 * 可换行的 flex 行，不用固定列宽的 grid——上一版就是把四个定宽列塞进一行，按钮被挤出
 * 可视区。
 *
 * 配色只用 `--dsw-alias-*` 语义 token；主按钮必须成对使用
 * `button-primary-fill` + `label-primary-foreground`（上一版用 brand-primary 打底、
 * 白字，深色主题下 brand 偏亮 → 白底白字，按钮"消失"）。
 *
 * @module dsh-idx/client
 */

window.__ModuleLoader__.load({
  id: 'dsh-idx',
  factory: (require) => {
    const module = { exports: {} };
    const exports = module.exports;

    const React = require('react');
    const { createElement: h, useCallback, useEffect, useMemo, useRef, useState } = React;

    const RPC_PATH = '/api/idx/rpc';
    const RPC_TIMEOUT_MS = 30_000;

    const MODES = [
      { value: 'off', label: '关闭', hint: '不注册工具与提示段' },
      { value: 'manual', label: '仅工具', hint: '注册 idx 工具与提示段，不自动同步' },
      { value: 'auto', label: '自动', hint: '回合结束按预算把索引追上代码' },
    ];

    /** 根锁持有者 → 卡片上看得懂的状态词（与 rpc.js 的 OWNER_LABEL 同一套语义）。 */
    const LOCK_LABEL = {
      auto: '正在自动同步',
      sync: '正在同步',
      build: '正在建索引',
      remove: '正在删除',
      rules: '正在改文件类型',
    };

    /** 语义 token。 */
    /** 日志一次最多渲染多少行：日志不封顶，但一次性铺上万行 DOM 会卡，按"最近 N 条"展示。 */
    const LOG_ROWS = 500;

    const T = {
      text: 'var(--dsw-alias-label-primary)',
      dim: 'var(--dsw-alias-label-secondary)',
      faint: 'var(--dsw-alias-label-tertiary)',
      border: 'var(--dsw-alias-border-l1)',
      borderStrong: 'var(--dsw-alias-border-l2)',
      card: 'var(--dsw-alias-card-fill)',
      cardHover: 'var(--dsw-alias-card-fill-hover)',
      hoverBg: 'var(--dsw-alias-interactive-bg-hover)',
      btnFill: 'var(--dsw-alias-button-primary-fill)',
      btnHover: 'var(--dsw-alias-button-primary-hover)',
      btnText: 'var(--dsw-alias-label-primary-foreground)',
      focus: 'var(--dsw-focus-ring-color, var(--dsw-alias-state-business-primary))',
      ok: 'var(--dsw-alias-state-success-primary)',
      warn: 'var(--dsw-alias-state-warn-primary)',
      error: 'var(--dsw-alias-state-error-primary)',
      layer2: 'var(--dsw-alias-bg-layer-2)',
      elevated: 'var(--dsw-alias-bg-elevated)',
    };

    // ── 基础设施 ───────────────────────────────────────────────────────────

    /**
     * 调一次面板 RPC。
     * @param method - 方法名。
     * @param args - 参数。
     * @returns `data`。
     */
    async function rpc(method, args = {}) {
      let response;
      try {
        response = await fetch(RPC_PATH, {
          method: 'POST',
          headers: { 'content-type': 'application/json' },
          credentials: 'same-origin',
          body: JSON.stringify({ method, args }),
          signal: AbortSignal.timeout(RPC_TIMEOUT_MS),
        });
      } catch (cause) {
        if (cause?.name === 'TimeoutError' || cause?.name === 'AbortError') throw new Error('面板 RPC 超时');
        throw cause;
      }
      const payload = await response.json().catch(() => ({ ok: false, error: `HTTP ${response.status}` }));
      if (payload?.ok !== true) throw new Error(payload?.error ?? `HTTP ${response.status}`);
      return payload.data;
    }

    /** 路径缩成 `~/…`。 */
    function shortenPath(path) {
      const home = localStorage.getItem('dsh-idx.home');
      if (typeof path !== 'string') return '';
      if (typeof home === 'string' && home !== '' && path.startsWith(home)) return `~${path.slice(home.length)}`;
      return path;
    }

    /** 路径最后一段。 */
    function baseName(path) {
      if (typeof path !== 'string') return '';
      const parts = path.split('/').filter(Boolean);
      return parts.length === 0 ? path : parts[parts.length - 1];
    }

    /**
     * `16:02`——按**本地**时区。
     *
     * 日志与运行态里存的是 `toISOString()`（UTC，形如 `2026-11-13T22:34:11.716Z`）。
     * 直接切 `iso.slice(11, 16)` 拿到的是 UTC 钟点：本地 06:34 会显示成 22:34，
     * 而"今天"的分组键（`log.js` / `budget.js` 的 `dayKey`）与预算日切都是本地时区
     * ——同一屏两套时钟，用户只能以为日志记错了。
     */
    function shortTime(iso) {
      if (typeof iso !== 'string' || iso === '') return undefined;
      const date = new Date(iso);
      if (Number.isNaN(date.getTime())) return undefined;
      const pad = (n) => String(n).padStart(2, '0');
      return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
    }

    /** 金额：两位小数，不足一分显示 `<¥0.01`。 */
    function money(value) {
      const n = typeof value === 'number' && Number.isFinite(value) ? value : 0;
      if (n > 0 && n < 0.01) return '<¥0.01';
      return `¥${n.toFixed(2)}`;
    }

    /** 后缀判据：与 CLI 的 normalizeExtensions 同口径（这里只做写前预检，最终以 idx 的校验为准）。 */
    const EXT_RE = /^[a-z0-9][a-z0-9_+-]*$/;

    /** 把用户输入折成规范后缀：小写、去掉一个前导点。 */
    function normalizeExt(raw) {
      return String(raw ?? '').trim().toLowerCase().replace(/^\./, '');
    }

    /** 后缀的非法原因；合法返回 undefined。 */
    function extProblem(ext) {
      if (ext === '') return '后缀不能为空';
      if (/\s/.test(ext)) return '后缀不能含空格';
      if (ext.includes('/')) return '后缀不能含 /（路径匹配请用 exclude 规则）';
      if (ext.includes('.')) return '只写扩展名，例如 vue 而不是 .vue 之外的形式；不要写 a.b';
      if (!EXT_RE.test(ext)) return '后缀只能用字母、数字、下划线、加号、连字符';
      return undefined;
    }

    /** 两个后缀列表的差集（排序后）。 */
    function diffTypes(before, after) {
      const oldSet = new Set(before);
      const newSet = new Set(after);
      return {
        added: after.filter((ext) => !oldSet.has(ext)).sort(),
        removed: before.filter((ext) => !newSet.has(ext)).sort(),
      };
    }

    /** 后缀列表 → `.a、.b`；空列表给「无」。 */
    function joinExts(exts) {
      return exts.length === 0 ? '无' : exts.map((ext) => `.${ext}`).join('、');
    }

    // ── 基础组件 ───────────────────────────────────────────────────────────

    /** 按钮。手写 bundle 没有 CSS 层，hover/focus 用状态模拟。 */
    function Btn({ children, onClick, disabled, tone = 'ghost', title, ariaLabel, autoFocus, buttonRef }) {
      const [hover, setHover] = useState(false);
      const [focus, setFocus] = useState(false);
      const primary = tone === 'primary';
      const quiet = tone === 'quiet';
      const danger = tone === 'danger';
      return h('button', {
        type: 'button',
        ref: buttonRef,
        title,
        'aria-label': ariaLabel,
        autoFocus,
        onClick,
        disabled,
        onMouseEnter: () => setHover(true),
        onMouseLeave: () => setHover(false),
        onFocus: () => setFocus(true),
        onBlur: () => setFocus(false),
        style: {
          height: 28,
          padding: quiet ? '0 6px' : '0 11px',
          borderRadius: 7,
          fontSize: 12,
          fontWeight: primary ? 500 : 400,
          cursor: disabled ? 'default' : 'pointer',
          color: disabled ? T.faint : primary ? T.btnText : danger ? T.error : T.text,
          background: primary ? (hover && !disabled ? T.btnHover : T.btnFill) : (hover && !disabled ? T.hoverBg : 'transparent'),
          border: `1px solid ${primary || quiet ? 'transparent' : danger ? (hover || focus ? T.error : 'transparent') : T.borderStrong}`,
          opacity: disabled ? 0.4 : 1,
          outline: focus ? `2px solid ${T.focus}` : 'none',
          outlineOffset: 2,
          transition: 'background-color 120ms ease, border-color 120ms ease',
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          gap: 6,
          whiteSpace: 'nowrap',
        },
      }, children);
    }

    /** 三态分段控件。 */
    function Segmented({ value, onChange, disabled }) {
      return h('div', {
        role: 'group',
        'aria-label': '索引模式',
        style: {
          display: 'inline-flex',
          padding: 2,
          border: `1px solid ${T.border}`,
          borderRadius: 8,
          background: T.layer2,
          gap: 2,
        },
      }, MODES.map((mode) => {
        const active = mode.value === value;
        return h('button', {
          key: mode.value,
          type: 'button',
          title: mode.hint,
          'aria-pressed': active,
          disabled,
          onClick: () => { if (!disabled && !active) onChange(mode.value); },
          style: {
            height: 22,
            padding: '0 9px',
            borderRadius: 6,
            border: 'none',
            fontSize: 12,
            cursor: disabled ? 'default' : 'pointer',
            color: active ? T.text : T.dim,
            background: active ? T.card : 'transparent',
            fontWeight: active ? 500 : 400,
          },
        }, mode.label);
      }));
    }

    /** 状态徽标：色点 + 文案。 */
    function Badge({ tone, children }) {
      const color = tone === 'error' ? T.error : tone === 'warn' ? T.warn : tone === 'ok' ? T.ok : T.dim;
      return h('span', {
        style: { display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12, color, whiteSpace: 'nowrap' },
      },
      h('span', { style: { width: 6, height: 6, borderRadius: 999, background: color, flex: 'none' } }),
      children);
    }

    /** 元信息：`a · b · c`。 */
    function Meta({ items }) {
      const shown = items.filter(Boolean);
      return h('div', {
        style: { display: 'flex', flexWrap: 'wrap', gap: '2px 0', fontSize: 11, color: T.dim, lineHeight: '16px' },
      }, shown.map((item, index) => h('span', {
        key: String(index),
        style: { display: 'inline-flex', alignItems: 'center' },
      },
      index > 0 ? h('span', { style: { margin: '0 8px', opacity: 0.45 } }, '·') : null,
      item)));
    }

    /** 元信息里的可点击项（下划线在 hover 时才明显）。 */
    function MetaLink({ onClick, title, children }) {
      const [hover, setHover] = useState(false);
      return h('span', {
        role: 'button',
        tabIndex: 0,
        title,
        onClick,
        onKeyDown: (event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); onClick(); } },
        onMouseEnter: () => setHover(true),
        onMouseLeave: () => setHover(false),
        style: {
          cursor: 'pointer',
          color: hover ? T.text : T.dim,
          borderBottom: `1px dashed ${hover ? T.borderStrong : T.border}`,
          outline: 'none',
        },
      }, children);
    }

    /** 数字输入框：面板里所有"要填个数"的地方共用一套尺寸与校验提示。 */
    function NumberField({ value, onChange, min, max, step, width = 64, title, invalid }) {
      const [focus, setFocus] = useState(false);
      return h('input', {
        type: 'number',
        value,
        min,
        max,
        step,
        title,
        onChange: (event) => onChange(event.target.value),
        onFocus: () => setFocus(true),
        onBlur: () => setFocus(false),
        style: {
          width,
          height: 26,
          padding: '0 7px',
          borderRadius: 7,
          fontSize: 12,
          fontVariantNumeric: 'tabular-nums',
          border: `1px solid ${invalid ? T.error : focus ? T.focus : T.borderStrong}`,
          background: T.card,
          color: T.text,
          outline: 'none',
        },
      });
    }

    /** 条目类型 → 中文标签。 */
    const KIND_LABEL = { build: '建索引', sync: '同步', error: '失败', note: '降级', drift: '漂移' };

    /**
     * 今日动态：所有工作区共用一份日志，最新的在最上面。
     *
     * 只渲染当天、最多 {@link LOG_ROWS} 行（进面板时不会因为日志长而卡）。
     */
    function LogPanel({ entries }) {
      const list = (Array.isArray(entries) ? entries : []).slice().reverse().slice(0, LOG_ROWS);
      const stats = summarizeLog(entries);
      return h('div', { style: { display: 'flex', flexDirection: 'column', gap: 6 } },
        h('div', { style: { display: 'flex', alignItems: 'baseline', gap: 8, flexWrap: 'wrap' } },
          h('span', { style: { fontSize: 12, fontWeight: 600, color: T.text } }, '今天的索引动作'),
          h('span', { style: { fontSize: 11, color: T.faint } }, stats.count === 0
            ? '今天还没有索引动作'
            : `共 ${stats.count} 条 · 涉及 ${stats.files} 个文件 · 约 ${money(stats.yuan)}${stats.fails > 0 ? ` · ${stats.fails} 条异常` : ''}${stats.count > LOG_ROWS ? ` · 下面只显示最近 ${LOG_ROWS} 条` : ''}`)),
        list.length === 0
          ? null
          : h('div', {
            style: { border: `1px solid ${T.border}`, borderRadius: 10, background: T.card, maxHeight: 190, overflowY: 'auto' },
          },
          list.map((entry, index) => h('div', {
            key: `${entry.at}|${entry.root}|${index}`,
            style: {
              display: 'flex', alignItems: 'baseline', gap: 8, padding: '6px 10px', fontSize: 11,
              color: T.dim, borderTop: index === 0 ? 'none' : `1px solid ${T.border}`,
            },
          },
          h('span', { style: { color: T.faint, fontVariantNumeric: 'tabular-nums', whiteSpace: 'nowrap' } }, shortTime(entry.at)),
          h('span', {
            style: {
              whiteSpace: 'nowrap',
              color: entry.ok === false ? T.error : entry.kind === 'sync' ? T.ok : entry.kind === 'build' ? T.text : T.warn,
            },
          }, KIND_LABEL[entry.kind] ?? entry.kind),
          h('span', {
            title: entry.root,
            style: { maxWidth: 150, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' },
          }, baseName(entry.root)),
          h('span', {
            style: { flex: '1 1 120px', minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' },
          }, entry.text === '' ? '' : entry.text),
          typeof entry.yuan === 'number'
            ? h('span', { style: { color: T.faint, whiteSpace: 'nowrap' } }, money(entry.yuan))
            : null))),
      );
    }

    // ── 业务组件 ───────────────────────────────────────────────────────────

    /**
     * 浮动提示条。
     *
     * 用 `position: fixed` 脱离文档流：上一版把它放在 flex 列里，切换模式时提示出现/消失
     * 会把整页上下顶一次，看起来像抖动。`pointer-events: none` 只留给关闭按钮，避免
     * 挡住下面卡片的点击。
     */
    function Toast({ notice, onClose }) {
      if (notice === undefined || notice === null) return null;
      const tone = notice.tone === 'error' ? T.error : notice.tone === 'warn' ? T.warn : T.ok;
      return h('div', {
        role: notice.tone === 'error' ? 'alert' : 'status',
        style: {
          position: 'fixed',
          left: '50%',
          bottom: 28,
          transform: 'translateX(-50%)',
          zIndex: 2147483000,
          pointerEvents: 'none',
          display: 'flex',
          alignItems: 'center',
          gap: 8,
          maxWidth: 'min(520px, calc(100vw - 48px))',
          padding: '9px 8px 9px 12px',
          borderRadius: 10,
          border: `1px solid ${tone}`,
          background: T.elevated,
          boxShadow: '0 10px 28px rgba(0, 0, 0, 0.38)',
          color: T.text,
          fontSize: 12,
          lineHeight: '18px',
        },
      },
      h('span', { style: { flex: '1 1 auto', minWidth: 0 } }, notice.text),
      h('button', {
        type: 'button',
        'aria-label': '关闭提示',
        onClick: onClose,
        style: {
          pointerEvents: 'auto',
          border: 'none',
          background: 'transparent',
          color: T.dim,
          cursor: 'pointer',
          fontSize: 14,
          lineHeight: 1,
          padding: 4,
          borderRadius: 6,
        },
      }, '×'));
    }

    /** 模式说明的一行：术语 + 解释。 */
    function ModeLegendRow({ term, children }) {
      return h('div', { style: { display: 'flex', gap: 10, alignItems: 'baseline' } },
        h('span', { style: { flex: '0 0 44px', color: T.dim } }, term),
        h('span', { style: { flex: '1 1 auto', minWidth: 0 } }, children));
    }

    /**
     * 一次需要确认的动作前的确认条。
     *
     * 两个消费者：建索引（付费）与删除工作区（不可撤销）。`danger` 改边框与确认键语气；
     * 内联确认条不是模态对话框，用 `role="group"` + `aria-live` 让读屏播报，不假装 dialog。
     */
    function ConfirmBar({ text, onCancel, onConfirm, busy, confirmLabel = '开始', danger = false, label }) {
      return h('div', {
        role: 'group',
        'aria-live': 'polite',
        'aria-label': label ?? (danger ? '确认删除工作区' : '确认建索引'),
        style: {
          display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap',
          border: `1px solid ${danger ? T.error : T.warn}`, borderRadius: 8, padding: '8px 10px',
          fontSize: 12, lineHeight: '18px', color: T.text,
        },
      },
      h('span', { style: { flex: '1 1 240px' } }, text),
      // 打开确认条时焦点落在「取消」：破坏性动作的默认答案是"不做"。
      h(Btn, { onClick: onCancel, disabled: busy, autoFocus: true }, '取消'),
      h(Btn, { onClick: onConfirm, disabled: busy, tone: danger ? 'danger' : 'primary', ariaLabel: label }, confirmLabel));
    }

    /**
     * 「索引哪些文件类型」编辑器。
     *
     * 语义要点（与 `idx rules set-extensions` 一致）：
     *  - 白名单是**整体替换**，勾选框里的就是最终列表；
     *  - 改动写进**项目的** `<root>/.idx.toml`（规则必须随项目走，I7′），
     *    所以写前必须有确认条——它会改一个随仓库入库的文件，并让旧索引判过期；
     *  - 内置 27 种 + 项目自定义的并集都列出来，用户才加得回默认值；
     *  - `status.excluded.wrong_ext_top` 给出"检测到但没索引"的后缀与条数。
     */
    function FileTypeEditor({ rules, status, busy, onSave, onClose }) {
      // hooks 必须在任何 return 之前：rules 是异步到达的，组件会先挂载再拿到数据，
      // 提前 return 会让 hooks 顺序变化（React 会直接报错）。
      const current = Array.isArray(rules?.extensions) ? rules.extensions : [];
      const [draft, setDraft] = useState(current);
      const [input, setInput] = useState('');
      const [problem, setProblem] = useState();
      const [confirming, setConfirming] = useState(false);
      // 规则是异步到的：第一次拿到时把草稿同步成当前白名单；之后不再重置，
      // 否则后台刷新 rules 会把用户正在勾的改动冲掉。
      const seeded = useRef(false);
      useEffect(() => {
        if (seeded.current || rules === undefined) return;
        seeded.current = true;
        setDraft(Array.isArray(rules.extensions) ? rules.extensions : []);
      }, [rules]);

      if (rules === undefined) {
        return h('div', {
          style: { border: `1px solid ${T.border}`, borderRadius: 10, padding: '10px 12px', color: T.dim, fontSize: 11 },
        }, '正在读取这个项目的覆盖规则…');
      }
      const builtin = Array.isArray(rules.builtin_extensions) ? rules.builtin_extensions : [];

      const suggestions = (status?.excluded?.wrong_ext_top ?? [])
        .filter((item) => item && typeof item.ext === 'string' && item.ext !== '' && item.n > 0 && !draft.includes(item.ext));
      const extras = draft.filter((ext) => !builtin.includes(ext));
      const diff = diffTypes(current, draft);
      const empty = draft.length === 0;

      const toggle = (ext) => {
        setProblem(undefined);
        setDraft((prev) => (prev.includes(ext) ? prev.filter((item) => item !== ext) : [...prev, ext].sort()));
      };

      const addCustom = () => {
        const ext = normalizeExt(input);
        const bad = extProblem(ext);
        if (bad !== undefined) {
          setProblem(bad);
          return;
        }
        if (!draft.includes(ext)) setDraft((prev) => [...prev, ext].sort());
        setInput('');
        setProblem(undefined);
      };

      const saveLabel = busy ? '写入中…' : '确认写入';

      return h('div', {
        style: {
          border: `1px solid ${T.border}`, borderRadius: 10, padding: '10px 12px',
          background: T.layer2, display: 'flex', flexDirection: 'column', gap: 8,
          fontSize: 11, color: T.dim,
        },
      },
      h('div', { style: { display: 'flex', alignItems: 'baseline', gap: 8, flexWrap: 'wrap' } },
        h('span', { style: { fontSize: 12, fontWeight: 600, color: T.text } }, '索引哪些文件类型'),
        h('span', { style: { flex: '1 1 200px' } }, '勾选的就是白名单全部（整体替换，不是追加）。'),
        h(Btn, { onClick: onClose, disabled: busy, tone: 'quiet' }, '收起')),

      h('div', {
        style: { lineHeight: '17px', color: T.faint },
      }, '改动写进项目的 .idx.toml（随仓库入库，其他机器/CI 也会生效）；所有旧索引会判过期，需要点「建索引」重建。'),

      suggestions.length > 0
        ? h('div', { style: { display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' } },
          h('span', { style: { color: T.warn } }, `检测到未索引：`),
          suggestions.slice(0, 6).map((item) => h(Btn, {
            key: item.ext,
            onClick: () => toggle(item.ext),
            disabled: busy,
            title: `把 .${item.ext} 加进白名单（当前有 ${item.n} 个文件被挡在外面）`,
          }, `+ .${item.ext} ${item.n}`)))
        : null,

      h('div', {
        style: { display: 'flex', flexWrap: 'wrap', gap: '4px 0' },
      },
      builtin.map((ext) => h('label', {
        key: ext,
        style: {
          display: 'inline-flex', alignItems: 'center', gap: 5, width: 76,
          color: draft.includes(ext) ? T.text : T.dim, cursor: busy ? 'default' : 'pointer',
        },
      },
      h('input', {
        type: 'checkbox',
        checked: draft.includes(ext),
        disabled: busy,
        onChange: () => toggle(ext),
        style: { accentColor: T.focus, margin: 0 },
      }),
      `.${ext}`))),

      extras.length > 0
        ? h('div', { style: { display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' } },
          h('span', { style: { color: T.faint } }, '项目自定义：'),
          extras.map((ext) => h(Btn, {
            key: ext,
            onClick: () => toggle(ext),
            disabled: busy,
            tone: 'quiet',
            title: `从白名单移除 .${ext}`,
            ariaLabel: `移除后缀 ${ext}`,
          }, `.${ext} ×`)))
        : null,

      h('div', { style: { display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' } },
        h('span', { style: { color: T.faint } }, '其他后缀'),
        h('input', {
          type: 'text',
          value: input,
          placeholder: '如 vue 或 .svelte',
          disabled: busy,
          onChange: (event) => { setInput(event.target.value); setProblem(undefined); },
          onKeyDown: (event) => { if (event.key === 'Enter') { event.preventDefault(); addCustom(); } },
          style: {
            height: 26, width: 140, padding: '0 7px', borderRadius: 7, fontSize: 12,
            border: `1px solid ${problem === undefined ? T.borderStrong : T.error}`,
            background: T.card, color: T.text, outline: 'none',
          },
        }),
        h(Btn, { onClick: addCustom, disabled: busy || input.trim() === '' }, '加入')),

      problem !== undefined
        ? h('div', { style: { color: T.error } }, problem)
        : null,

      h('div', { style: { display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' } },
        h('span', { style: { flex: '1 1 120px', color: empty ? T.error : T.faint } },
          empty ? '至少要选一种，否则没有文件会进索引' : `已选 ${draft.length} 种`),
        h(Btn, { onClick: onClose, disabled: busy }, '取消'),
        h(Btn, {
          onClick: () => setConfirming(true),
          disabled: busy || empty || (diff.added.length === 0 && diff.removed.length === 0),
          tone: 'primary',
          title: '写入前会再确认一次',
        }, '写入…')),

      confirming
        ? h(ConfirmBar, {
          busy,
          label: '确认修改索引文件类型',
          confirmLabel: saveLabel,
          text: h('div', { style: { display: 'flex', flexDirection: 'column', gap: 3 } },
            h('span', null, `将文件类型从 ${current.length} 种改为 ${draft.length} 种（新增：${joinExts(diff.added)}；移除：${joinExts(diff.removed)}）。`),
            h('span', { style: { color: T.faint } },
              '写入项目的 .idx.toml 后，所有旧索引会判过期，需要重建；新增类型的文件按文件计费。')),
          onCancel: () => setConfirming(false),
          // 先收起确认条：busy 期间编辑器禁用；失败时 flash 说明原因，编辑器保持打开。
          onConfirm: () => { setConfirming(false); void onSave(draft); },
        })
        : null,
      );
    }

    /** 一张工作区卡片。 */
    function WorkspaceCard({ row, status, rules, busy, onMode, onAction, onLimits, onRemove, onTypes, onLoadRules }) {
      const runtime = row.runtime ?? {};
      const job = row.job ?? {};
      const config = row.config ?? {};
      const running = job.running === true;
      const [confirming, setConfirming] = useState(false);
      const [removing, setRemoving] = useState(false);
      const [deleting, setDeleting] = useState(false);
      const deleteRef = useRef(undefined);
      const [editingLimits, setEditingLimits] = useState(false);
      const [editingTypes, setEditingTypes] = useState(false);
      const [budgetDraft, setBudgetDraft] = useState('');
      const [filesDraft, setFilesDraft] = useState('');
      const [limitsError, setLimitsError] = useState();
      const missingIndex = status?.missingIndex === true;
      // 自动同步不产生 job，但占着根锁：这时删状态目录会和 `idx sync` 撞车。
      const lockedBy = typeof row.lockOwner === 'string' && row.lockOwner !== 'remove' ? row.lockOwner : undefined;
      const lockedText = lockedBy === undefined ? undefined : (LOCK_LABEL[lockedBy] ?? '有任务在跑');

      // 预算编辑的提交：先在本地把明显填错的挡掉，别让一次手滑写进配置文件。
      const saveLimits = () => {
        const yuan = Number(budgetDraft);
        if (!Number.isFinite(yuan) || yuan < 0 || yuan > 1000) {
          setLimitsError('每天上限要填 0–1000 之间的数字');
          return;
        }
        const files = Number(filesDraft);
        if (!Number.isInteger(files) || files < 1 || files > 500) {
          setLimitsError('单回合上限要填 1–500 的整数');
          return;
        }
        setLimitsError(undefined);
        setEditingLimits(false);
        onLimits(row.root, { dailyBudgetYuan: yuan, maxFilesPerTurn: files });
      };

      const tone = running ? 'warn' : runtime.degraded ? 'error' : status?.tone ?? (runtime.lastError ? 'warn' : 'dim');
      const label = running
        ? (job.kind === 'build' ? '建索引中' : '同步中')
        : runtime.degraded
          ? '已降级'
          : status?.label ?? (runtime.lastError ? '有错误' : '未检测');

      const drift = status?.drift ?? 0;
      const syncTitle = drift > 0
        ? `同步 ${drift} 个文件，约 ${money(drift * 0.006)}`
        : '增量同步一次（有漂移才会花钱）';

      return h('div', {
        style: {
          border: `1px solid ${T.border}`,
          borderRadius: 12,
          padding: '14px 16px',
          background: T.card,
          display: 'flex',
          flexDirection: 'column',
          gap: 8,
        },
      },
      h('div', { style: { display: 'flex', alignItems: 'flex-start', gap: 12, flexWrap: 'wrap' } },
        h('div', { style: { minWidth: 0, flex: '1 1 220px' } },
          h('div', { style: { fontSize: 14, fontWeight: 600, color: T.text, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, baseName(row.root)),
          h('div', { title: row.root, style: { fontSize: 11, color: T.dim, marginTop: 2, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, shortenPath(row.root)),
        ),
        h('div', { style: { display: 'flex', alignItems: 'center', gap: 10, paddingTop: 2 } },
          runtime.lastSyncAt !== undefined
            ? h('span', { style: { fontSize: 11, color: T.faint, whiteSpace: 'nowrap' } }, `同步于 ${shortTime(runtime.lastSyncAt)}`)
            : null,
          h(Badge, { tone }, label),
        ),
      ),

      h(Meta, {
        items: [
          config.mode === 'auto' ? '自动同步' : config.mode === 'manual' ? '仅工具' : '已关闭',
          config.shared === true ? '索引随仓库' : '索引本机',
          h(MetaLink, {
            title: '调整这个工作区的花销闸门',
            onClick: () => {
              setBudgetDraft(String(config.dailyBudgetYuan ?? 5));
              setFilesDraft(String(config.maxFilesPerTurn ?? 100));
              setLimitsError(undefined);
              setEditingLimits((open) => !open);
            },
          }, `预算 ${money(config.dailyBudgetYuan)}/天 · 单回合 ≤ ${config.maxFilesPerTurn ?? 100} 个`),
          // 文件类型入口：显示生效白名单的种数；读不到规则时给出可点的重试。
          h(MetaLink, {
            title: rules?.error !== undefined
              ? `读取覆盖规则失败：${rules.error}（点这里重试）`
              : '选择哪些后缀进索引（写入项目的 .idx.toml）',
            onClick: () => {
              // 只对首屏前 6 个工作区预读规则：其余卡片在这里按需拉，
              // 拉取期间编辑器显示"正在读取…"。
              if (rules === undefined) onLoadRules(row.root);
              if (rules?.error !== undefined) { onLoadRules(row.root); return; }
              setEditingTypes((open) => !open);
            },
          }, rules?.error !== undefined
            ? '文件类型读取失败'
            : `文件类型 ${Array.isArray(rules?.extensions) ? rules.extensions.length : '…'} 种`),
          // 只在真的花过钱时显示：v1 旧账无法归因，硬显示 ¥0.00 反而像在撒谎。
          row.spendToday !== undefined && row.spendToday.spendYuan > 0
            ? `今日 ${money(row.spendToday.spendYuan)} / ${money(config.dailyBudgetYuan)}`
            : undefined,
          drift > 0 ? `漂移 ${drift}` : status?.tone === 'ok' ? '与索引一致' : undefined,
          lockedText,
        ],
      }),

      editingLimits
        ? h('div', {
          style: {
            display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center',
            border: `1px solid ${T.border}`, borderRadius: 10, padding: '8px 10px',
            background: T.layer2, fontSize: 11, color: T.dim,
          },
        },
        h('span', null, '每天上限 ¥'),
        h(NumberField, { value: budgetDraft, onChange: setBudgetDraft, min: 0, max: 1000, step: 0.5, invalid: limitsError !== undefined }),
        h('span', { style: { opacity: 0.6 } }, '元'),
        h('span', { style: { margin: '0 4px', opacity: 0.4 } }, '·'),
        h('span', null, '单回合 ≤'),
        h(NumberField, { value: filesDraft, onChange: setFilesDraft, min: 1, max: 500, step: 1, width: 60, invalid: limitsError !== undefined }),
        h('span', null, '个文件'),
        h('div', { style: { flex: '1 1 12px' } }),
        h(Btn, { onClick: () => { setEditingLimits(false); setLimitsError(undefined); } }, '取消'),
        h(Btn, { onClick: saveLimits, tone: 'primary' }, '保存'))
        : null,

      editingLimits
        ? h('div', {
          style: { fontSize: 11, lineHeight: '16px', color: limitsError === undefined ? T.faint : T.error },
        }, limitsError ?? '额度按「这个工作区」单独算。单回合文件数超上限时本回合放弃，连续 3 次降级停手——这时手动点一次「同步」。')
        : null,

      editingTypes
        ? h(FileTypeEditor, {
          rules,
          status,
          busy,
          onClose: () => setEditingTypes(false),
          onSave: async (extensions) => {
            const saved = await onTypes(row.root, extensions);
            if (saved) setEditingTypes(false);
          },
        })
        : null,

      missingIndex || runtime.lastError !== undefined
        ? h('div', {
          style: {
            fontSize: 11, lineHeight: '16px', color: missingIndex ? T.warn : T.dim,
            background: T.layer2, borderRadius: 8, padding: '7px 10px', wordBreak: 'break-word',
          },
        }, missingIndex
          ? '这个目录还没有索引。先「建索引」，之后才能用 idx 工具与自动同步。'
          : runtime.lastError)
        : null,

      confirming
        ? h(ConfirmBar, {
          busy,
          text: '建索引会调用云端模型按文件计费（实测约 ¥0.006/文件，几百文件要十几分钟）。确认开始？',
          onCancel: () => setConfirming(false),
          onConfirm: () => { setConfirming(false); onAction('build', row.root); },
        })
        : null,

      removing
        ? h(ConfirmBar, {
          busy: deleting,
          danger: true,
          confirmLabel: deleting ? '删除中…' : '确认删除',
          label: `确认删除工作区 ${baseName(row.root)}`,
          text: h('div', { style: { display: 'flex', flexDirection: 'column', gap: 2 } },
            h('span', null, '删除 = 从这个面板移除工作区，并清掉本机的 stat 缓存与墓碑（想再启用要重新添加、重设模式与预算）。'),
            h('span', { style: { color: T.faint } },
              '不会删除 INDEX.md、.idx.toml、钩子与跨仓库共享的 ~/.cache/idx；'
              + '要彻底移除索引，请在项目里删掉 INDEX.md（随仓库共享的索引还需提交这次删除）。')),
          onCancel: () => { setRemoving(false); deleteRef.current?.focus(); },
          onConfirm: () => {
            // 独立于 busy：busy 对本根的任何操作都为真，用它会误显示"删除中…"。
            setDeleting(true);
            Promise.resolve(onRemove(row.root)).finally(() => setDeleting(false));
          },
        })
        : null,

      job.text !== undefined && job.text !== '' && !running
        ? h('div', {
          style: {
            fontSize: 11, lineHeight: '16px', color: job.ok ? T.ok : T.error,
            background: T.layer2, borderRadius: 8, padding: '7px 10px',
            maxHeight: 66, overflow: 'auto', whiteSpace: 'pre-wrap',
          },
        }, job.text.slice(-600))
        : null,

      h('div', { style: { display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center', marginTop: 2 } },
        h(Segmented, { value: config.mode ?? 'off', disabled: busy, onChange: (mode) => onMode(row.root, mode) }),
        h('div', { style: { flex: '1 1 8px' } }),
        h(Btn, { onClick: () => onAction('status', row.root), disabled: busy || running, title: '重新读取索引新鲜度' }, '检测'),
        h(Btn, {
          onClick: () => { setRemoving(false); setConfirming(true); },
          disabled: busy || running,
          title: '全量生成索引（花钱，首次用）',
        }, '建索引'),
        h(Btn, {
          onClick: () => onAction('sync', row.root),
          disabled: busy || running,
          tone: drift > 0 || missingIndex ? 'primary' : 'ghost',
          title: syncTitle,
        }, '同步'),
        h(Btn, {
          onClick: () => { setConfirming(false); setRemoving(true); },
          buttonRef: deleteRef,
          disabled: busy || running || lockedBy !== undefined,
          tone: 'danger',
          ariaLabel: `删除工作区 ${baseName(row.root)}`,
          title: lockedBy !== undefined
            ? `${lockedText}，等它结束再删除`
            : '从面板删除这个工作区，并清理本机状态缓存（不会删除 INDEX.md）',
        }, '删除'),
      ));
    }

    /** 添加工区：选择 + 添加 + 取消。 */
    function AddRow({ candidates, onAdd, onCancel, busy }) {
      const [value, setValue] = useState('');
      useEffect(() => setValue(''), [candidates.length]);
      const disabled = busy || value === '';
      return h('div', {
        style: {
          display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap',
          border: `1px solid ${T.border}`, borderRadius: 10, padding: 10, background: T.layer2,
        },
      },
      h('select', {
        value,
        onChange: (event) => setValue(event.target.value),
        style: {
          height: 28, flex: '1 1 220px', minWidth: 0,
          border: `1px solid ${T.borderStrong}`, borderRadius: 7,
          background: T.card, color: T.text, fontSize: 12, padding: '0 8px', outline: 'none',
        },
      },
      h('option', { value: '' }, candidates.length === 0 ? '没有可添加的工作区' : '选择工作区…'),
      candidates.map((root) => h('option', { key: root, value: root }, shortenPath(root)))),
      h(Btn, { onClick: () => onAdd(value), disabled, tone: 'primary' }, '添加'),
      h(Btn, { onClick: onCancel, disabled: busy, tone: 'quiet' }, '取消'));
    }

    /** 空状态。 */
    function EmptyState({ children }) {
      return h('div', {
        style: {
          border: `1px dashed ${T.borderStrong}`, borderRadius: 12,
          padding: '26px 18px', textAlign: 'center', color: T.dim, fontSize: 12, lineHeight: '20px',
        },
      },
      h('div', { style: { fontSize: 18, marginBottom: 4, opacity: 0.6 } }, '⌗'),
      h('div', { style: { color: T.text, fontSize: 13, marginBottom: 2 } }, '还没有启用索引的工作区'),
      h('div', null, '启用后，这个工作区的会话会多出三个只读工具，并用一条提示段引导模型先查索引。'),
      h('div', { style: { marginTop: 12, display: 'flex', justifyContent: 'center' } }, children));
    }

    /** 设置页的「索引」一节。 */
    function IdxSection() {
      const [state, setState] = useState(undefined);
      const [error, setError] = useState(undefined);
      const [notice, setNotice] = useState(undefined);
      const [busyRoot, setBusyRoot] = useState(undefined);
      const [statuses, setStatuses] = useState({});
      const [rulesByRoot, setRulesByRoot] = useState({});
      const [adding, setAdding] = useState(false);
      const [logOpen, setLogOpen] = useState(false);
      // 删除成功但"仍生效"的工作区：toast 6 秒就没了，这条常驻到本页关闭或重新添加。
      const [stillEnabled, setStillEnabled] = useState([]);
      const noticeTimer = useRef(undefined);

      const flash = useCallback((tone, text) => {
        setNotice({ tone, text });
        clearTimeout(noticeTimer.current);
        noticeTimer.current = setTimeout(() => setNotice(undefined), 6000);
      }, []);
      useEffect(() => () => clearTimeout(noticeTimer.current), []);

      const loadStatus = useCallback(async (root) => {
        setStatuses((prev) => ({ ...prev, [root]: { ...(prev[root] ?? {}), checking: true } }));
        try {
          const data = await rpc('status', { root });
          if (data?.error !== undefined) {
            setStatuses((prev) => ({
              ...prev,
              [root]: { tone: 'warn', label: '未建立', missingIndex: /未建立索引/.test(String(data.error)), detail: data.error },
            }));
            return;
          }
          const drift = Number(data.drift ?? 0);
          setStatuses((prev) => ({
            ...prev,
            [root]: {
              tone: data.status === 'CLEAN' ? 'ok' : 'warn',
              label: data.status,
              drift,
              srcKind: data.srcKind,
              // 「后缀非白名单」分布：文件类型编辑器据此给出「检测到未索引」建议。
              excluded: data.excluded,
              cov: data.cov,
              detail: drift > 0 ? `${data.srcKind} 后端 ｜ 漂移 ${drift} 个文件` : `${data.srcKind} 后端 ｜ 与索引一致`,
            },
          }));
        } catch (cause) {
          setStatuses((prev) => ({ ...prev, [root]: { tone: 'error', label: '检测失败', detail: String(cause?.message ?? cause) } }));
        }
      }, []);

      /** 读一个工作区的生效覆盖规则（文件类型选择器要用）。 */
      const loadRules = useCallback(async (root) => {
        try {
          const data = await rpc('rules', { root });
          setRulesByRoot((prev) => ({ ...prev, [root]: data }));
        } catch (cause) {
          setRulesByRoot((prev) => ({ ...prev, [root]: { error: String(cause?.message ?? cause) } }));
        }
      }, []);

      const refresh = useCallback(async () => {
        try {
          const data = await rpc('state');
          if (typeof data?.home === 'string') localStorage.setItem('dsh-idx.home', data.home);
          setState(data);
          setError(undefined);
          return data;
        } catch (cause) {
          setError(String(cause?.message ?? cause));
          return undefined;
        }
      }, []);

      useEffect(() => {
        void (async () => {
          const data = await refresh();
          for (const row of (data?.workspaces ?? []).slice(0, 6)) {
            void loadStatus(row.root);
            void loadRules(row.root);
          }
        })();
      }, [refresh, loadStatus, loadRules]);

      // 有任务在跑就轮询；任务**刚跑完**的那一刻补一次 status（漂移与花费都在那里），
      // 否则卡片会一直挂着开始前的漂移数。
      const wasRunning = useRef(new Set());
      useEffect(() => {
        const rows = state?.workspaces ?? [];
        const running = rows.filter((row) => row.job?.running === true).map((row) => row.root);
        const finished = [...wasRunning.current].filter((root) => !running.includes(root));
        wasRunning.current = new Set(running);
        for (const root of finished) void loadStatus(root);
        // 自动同步不产生 job，只占锁；不轮询的话 lockOwner 会永远停在旧快照上，
        // 删除键会一直置灰到用户手动刷新。
        const locked = rows.some((row) => typeof row.lockOwner === 'string');
        if (running.length === 0 && !locked) return undefined;
        const timer = setTimeout(() => { void refresh(); }, 1500);
        return () => clearTimeout(timer);
      }, [state, refresh, loadStatus]);

      const act = useCallback(async (root, label, fn) => {
        setBusyRoot(root);
        try {
          const message = await fn();
          if (message !== undefined) {
            if (typeof message === 'string') flash('ok', message);
            else flash(message.tone ?? 'ok', message.text);
          }
        } catch (cause) {
          flash('error', `${label}失败：${String(cause?.message ?? cause)}`);
        } finally {
          setBusyRoot(undefined);
          await refresh();
        }
      }, [flash, refresh]);

      const onMode = useCallback((root, mode) => {
        void act(root, '切换模式', async () => {
          const patch = { mode };
          if (mode === 'auto') patch.shared = false;
          await rpc('setMode', { root, patch });
          return `已切换为「${MODES.find((m) => m.value === mode)?.label ?? mode}」`;
        });
      }, [act]);

      const onLimits = useCallback((root, patch) => {
        void act(root, '调整预算', async () => {
          await rpc('setLimits', { root, patch });
          return `已保存：每天 ${money(patch.dailyBudgetYuan)}，单回合 ≤ ${patch.maxFilesPerTurn} 个文件`;
        });
      }, [act]);

      /**
       * 写后缀白名单。成功后刷新规则与状态（cov 变了 → 下次 status 报 OVERDUE）。
       * 返回 true 让卡片关闭编辑器；失败由 flash 说明原因。
       */
      const onTypes = useCallback(async (root, extensions) => {
        setBusyRoot(root);
        try {
          const data = await rpc('setExtensions', { root, extensions });
          const change = data?.change ?? {};
          const added = joinExts(Array.isArray(change.added) ? change.added : []);
          const removed = joinExts(Array.isArray(change.removed) ? change.removed : []);
          flash('ok', `已写入 .idx.toml：文件类型 ${change.before_count ?? '?'} → ${change.after_count ?? extensions.length} 种`
            + `（新增 ${added}；移除 ${removed}）。请点「建索引」重建索引。`);
          await Promise.all([loadRules(root), loadStatus(root)]);
          return true;
        } catch (cause) {
          flash('error', `修改文件类型失败：${String(cause?.message ?? cause)}`);
          return false;
        } finally {
          setBusyRoot(undefined);
        }
      }, [flash, loadRules, loadStatus]);

      const onAction = useCallback((action, root) => {
        void act(root, action === 'status' ? '检测' : action === 'build' ? '建索引' : '同步', async () => {
          if (action === 'status') { await loadStatus(root); return undefined; }
          if (action === 'build') {
            const data = await rpc('build', { root });
            if (data?.started !== true) return `没有启动：${data?.reason ?? '未知原因'}`;
            return '已开始建索引，进度显示在卡片里';
          }
          const data = await rpc('syncNow', { root });
          if (data?.started !== true) return `没有启动：${data?.reason ?? '未知原因'}`;
          return '已开始同步，进度显示在卡片里';
        });
      }, [act, loadStatus]);

      const onRemove = useCallback((root) => act(root, '删除工作区', async () => {
        const data = await rpc('removeWorkspace', { root });
        if (data?.removed !== true) return '这个工作区已经不在列表里';
        setStatuses((prev) => {
          const next = { ...prev };
          delete next[root];
          return next;
        });
        // 它已经不在 rows 里了，别再对已删的根补一次状态探测（会写进今日动态）。
        wasRunning.current.delete(root);

        const state = data.state ?? {};
        const cleaned = state.removed === true;
        const absent = state.existed === false;
        const cleanupText = cleaned
          ? '，本机状态缓存已清理'
          : absent
            ? '（本机状态缓存本来就不存在）'
            : '';

        /** 记一条"已删除但仍生效"的常驻警示（toast 会消失）。 */
        const remember = (mode, where) => {
          setStillEnabled((prev) => [...prev.filter((item) => item.root !== root), { root, mode, where }]);
        };

        if (data.effectiveModeUnknown === true) {
          const where = data.projectPath ?? data.globalPath ?? '配置文件';
          remember('未知', where);
          return {
            tone: 'warn',
            text: `已从面板删除工作区「${baseName(root)}」${cleanupText}，但读不出当前生效模式（配置读取失败）。`
              + `请检查 ${where}。INDEX.md 未删除。`,
          };
        }

        // 删清单 ≠ 关掉：项目层 `.dsh/idx.json` 或全局 defaultMode 仍可能启用它。
        if (typeof data.effectiveMode === 'string' && data.effectiveMode !== 'off') {
          const where = data.source === 'project'
            ? `项目里的 ${data.projectPath ?? '.dsh/idx.json'}`
            : `全局 defaultMode（${data.globalPath ?? 'settings/idx-index.json'}）`;
          remember(data.effectiveMode, where);
          const consequence = data.effectiveMode === 'auto'
            ? 'idx 工具与回合末自动同步仍会生效'
            : data.effectiveMode === 'manual'
              ? 'idx 工具与提示段仍会生效（不会自动同步）'
              : `生效模式仍为「${data.effectiveMode}」`;
          return {
            tone: 'warn',
            text: `已从面板删除工作区「${baseName(root)}」${cleanupText}，但${where}仍把它设为「${data.effectiveMode}」，`
              + `${consequence}。要彻底关闭，请把该配置的 mode 改成 "off"。INDEX.md 未删除。`,
          };
        }

        // 真正的清理失败不能用成功语气：缓存还在，用户需要知道。
        if (!cleaned && !absent) {
          return {
            tone: 'warn',
            text: `已删除工作区「${baseName(root)}」的配置，但本机状态缓存未清理：`
              + `${state.reason ?? '原因未知'}。INDEX.md 未删除。`,
          };
        }
        return `已删除工作区「${baseName(root)}」${cleanupText}。INDEX.md 未删除。`;
      }), [act]);

      const onAdd = useCallback((root) => {
        setAdding(false);
        void act(root, '添加工作区', async () => {
          await rpc('setMode', { root, patch: { mode: 'manual' } });
          void loadStatus(root);
          return '已添加，默认「仅工具」';
        });
      }, [act, loadStatus]);

      const logCount = (state?.logToday?.entries ?? []).length;
      const rows = state?.workspaces ?? [];
      const known = useMemo(() => new Set(rows.map((row) => row.root)), [rows]);
      const candidates = useMemo(() => (state?.candidates ?? []).filter((root) => !known.has(root)), [state, known]);
      const busy = busyRoot !== undefined;

      if (state === undefined && error === undefined) {
        return h('div', { style: { padding: 24, color: T.dim, fontSize: 12 } }, '正在读取索引状态…');
      }

      return h('div', {
        style: { display: 'flex', flexDirection: 'column', gap: 12, padding: '2px 0 20px', maxWidth: 720, color: T.text, fontSize: 12 },
      },
      // 工具栏
      h('div', { style: { display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' } },
        h(Badge, { tone: state?.bin?.available ? 'ok' : 'error' }, state?.bin?.available ? 'idx 可执行' : 'idx 不可用'),
        h('span', {
          title: state?.bin?.path,
          style: { color: T.faint, flex: '1 1 160px', minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: 11 },
        }, state?.bin?.path ?? ''),
        h('span', { style: { color: T.dim, whiteSpace: 'nowrap', fontSize: 11 } }, `今日合计 ${money(state?.budgetToday?.spendYuan ?? 0)}`),
        candidates.length > 0 ? h(Btn, { onClick: () => setAdding(true), disabled: busy || adding }, '＋ 添加工作区') : null,
        h(Btn, { onClick: () => void refresh(), disabled: busy, tone: 'quiet', title: '重新读取面板状态' }, '刷新'),
      ),

      error !== undefined
        ? h('div', {
          style: { border: `1px solid ${T.error}`, color: T.error, borderRadius: 8, padding: '10px 12px', fontSize: 12, lineHeight: '18px' },
        },
        h('div', { style: { marginBottom: 6 } }, `读取面板状态失败：${error}`),
        h(Btn, { onClick: () => void refresh() }, '重试'))
        : null,

      adding
        ? h(AddRow, { candidates, busy, onAdd, onCancel: () => setAdding(false) })
        : null,

      stillEnabled.filter((item) => !known.has(item.root)).length > 0
        ? h('div', {
          style: {
            border: `1px solid ${T.warn}`, background: T.layer2, borderRadius: 10,
            padding: '10px 12px', display: 'flex', flexDirection: 'column', gap: 6,
            fontSize: 11, lineHeight: '17px',
          },
        },
        h('div', { style: { display: 'flex', alignItems: 'baseline', gap: 8, flexWrap: 'wrap' } },
          h('span', { style: { color: T.warn, fontWeight: 600 } }, '已删除，但仍然生效'),
          h('span', { style: { color: T.dim, flex: '1 1 200px' } },
            '这些工作区已从列表移除，但下面的配置还启用着它们；把对应 mode 改成 "off" 才算真正关闭。'),
          h(Btn, { onClick: () => setStillEnabled([]), tone: 'quiet' }, '知道了')),
        stillEnabled.filter((item) => !known.has(item.root)).map((item) => h('div', {
          key: item.root,
          style: { color: T.dim, wordBreak: 'break-word' },
        }, `${item.where} ｜ mode=${item.mode}`)))
        : null,

      rows.length === 0
        ? h(EmptyState, null, h(AddRow, { candidates, busy, onAdd, onCancel: () => setAdding(false) }))
        : h('div', { style: { display: 'flex', flexDirection: 'column', gap: 10 } },
          rows.map((row) => h(WorkspaceCard, {
            key: row.root,
            row,
            status: statuses[row.root],
            rules: rulesByRoot[row.root],
            busy: busyRoot === row.root,
            onMode,
            onAction,
            onLimits,
            onRemove,
            onTypes,
            onLoadRules: loadRules,
          }))),

      // 三种模式的常驻说明：用户要能一眼看出「仅工具」和「自动」的差别
      h('div', {
        style: { display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11, lineHeight: '17px', color: T.faint, marginTop: 2 },
      },
      h(ModeLegendRow, { term: '关闭' }, '不注册任何东西：这个工作区的会话看不到 idx 工具，也没有提示段。'),
      h(ModeLegendRow, { term: '仅工具' }, '注册 idx_status / idx_read / idx_verify 三个只读工具和一条提示段，但不自动同步——索引落后时要你手动点「建索引 / 同步」。'),
      h(ModeLegendRow, { term: '自动' }, '在「仅工具」之上，每回合结束按预算把索引追上代码；单飞，连续 3 次追不平会降级等你手动处理。'),
      h('span', { style: { marginTop: 2 } }, '切换立即生效，无需重启。')),

      // 日志默认收起：最下方一个按钮，点开才看；按钮上带条数，免得"有没有事"都要进去才知道
      logOpen ? h(LogPanel, { entries: state?.logToday?.entries }) : null,
      h('div', { style: { display: 'flex', alignItems: 'center', gap: 8, marginTop: 2 } },
        h(Btn, {
          onClick: () => setLogOpen((open) => !open),
          tone: 'quiet',
          title: '今天所有工作区的索引动作（只留当天）',
        }, logOpen ? '收起日志' : `日志${logCount > 0 ? ` · ${logCount}` : ''}`),
        h('span', { style: { fontSize: 11, color: T.faint } }, logOpen ? '' : '建索引、同步、漂移未同步都在这里')),
      // 提示条浮在页面上方（fixed），不占流式布局，避免切换模式时整页上下跳
      h(Toast, { notice, onClose: () => setNotice(undefined) }),
      );
    }

    /**
     * client 入口。
     * @param ctx - client 插件上下文。
     */
    function apply(ctx) {
      ctx.effect(() => ctx.slots.inject('settings.section', () => ctx.slots.register(
        { name: 'settings.section', id: 'idx', order: 26, label: '索引' },
        IdxSection,
      )), 'idx: settings section');
    }

    exports.apply = apply;
    exports.inject = ['slots'];
    /**
     * 今日动态的汇总：次数、花费、失败次数、涉及文件数。
     *
     * @param entries - 日志条目数组。
     * @returns `{ count, yuan, files, fails }`。
     */
    function summarizeLog(entries) {
      const list = Array.isArray(entries) ? entries : [];
      let yuan = 0;
      let files = 0;
      let fails = 0;
      for (const entry of list) {
        if (typeof entry?.yuan === 'number') yuan += entry.yuan;
        if (typeof entry?.files === 'number') files += entry.files;
        if (entry?.ok === false) fails += 1;
      }
      return { count: list.length, yuan: Math.round(yuan * 1e4) / 1e4, files, fails };
    }

    exports.__logic = {
      shortenPath, baseName, shortTime, money, MODES, summarizeLog,
      normalizeExt, extProblem, diffTypes, joinExts,
    };
    return module.exports;
  },
});
