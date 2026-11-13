/**
 * dsh-idx —— client 半边（浏览器）。
 *
 * 手写 bundle：`window.__ModuleLoader__.load({ id, factory })`，factory 内只 `require`
 * 平台种子 `react`，不需要构建链。
 *
 * 落点：设置 →「索引」。版式按「一张工作区一张卡」组织，宽度只受容器约束：
 * 卡片内部用**可换行的 flex 行**（不用固定列宽的 grid），窄到 420px 也不会把按钮挤出去。
 *
 * 数据面：`POST /api/idx/rpc`（host 半边逐请求鉴权）。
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

    /** RPC 路径必须与 host 半边一致。 */
    const RPC_PATH = '/api/idx/rpc';
    const RPC_TIMEOUT_MS = 30_000;

    /** 模式文案。`hint` 只出现在按钮的 title 里，避免说明文字挤占版面。 */
    const MODES = [
      { value: 'off', label: '关闭', hint: '不注册工具与提示段' },
      { value: 'manual', label: '仅工具', hint: '注册 idx 工具与提示段，不自动同步' },
      { value: 'auto', label: '自动', hint: '回合结束按预算把索引追上代码' },
    ];

    /** 主题 token。只引用 `--dsw-alias-*`，不写死颜色。 */
    const T = {
      text: 'var(--dsw-alias-label-primary)',
      dim: 'var(--dsw-alias-label-secondary)',
      border: 'var(--dsw-alias-border-l1)',
      borderStrong: 'var(--dsw-alias-border-l2)',
      layer: 'var(--dsw-alias-bg-layer-1)',
      layer2: 'var(--dsw-alias-bg-layer-2)',
      brand: 'var(--dsw-alias-brand-primary)',
      ok: 'var(--dsw-alias-state-success-primary)',
      warn: 'var(--dsw-alias-state-warn-primary)',
      error: 'var(--dsw-alias-state-error-primary)',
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

    /** 取路径最后一段，用于卡片标题。 */
    function baseName(path) {
      if (typeof path !== 'string') return '';
      const parts = path.split('/').filter(Boolean);
      return parts.length === 0 ? path : parts[parts.length - 1];
    }

    /** `16:02` 这种短时间。 */
    function shortTime(iso) {
      if (typeof iso !== 'string' || iso.length < 16) return undefined;
      return iso.slice(11, 16);
    }

    /** 金额：固定两位，小于一分显示 `<¥0.01`。 */
    function money(value) {
      const n = typeof value === 'number' && Number.isFinite(value) ? value : 0;
      if (n > 0 && n < 0.01) return '<¥0.01';
      return `¥${n.toFixed(2)}`;
    }

    // ── 基础组件 ───────────────────────────────────────────────────────────

    /**
     * 按钮。hover / focus 用状态模拟（手写 bundle 里没有 CSS 层）。
     */
    function Btn({ children, onClick, disabled, tone = 'ghost', title }) {
      const [hover, setHover] = useState(false);
      const [focus, setFocus] = useState(false);
      const primary = tone === 'primary';
      const danger = tone === 'danger';
      return h('button', {
        type: 'button',
        title,
        onClick,
        disabled,
        onMouseEnter: () => setHover(true),
        onMouseLeave: () => setHover(false),
        onFocus: () => setFocus(true),
        onBlur: () => setFocus(false),
        style: {
          height: 30,
          padding: '0 12px',
          borderRadius: 8,
          fontSize: 12,
          fontWeight: primary ? 500 : 400,
          cursor: disabled ? 'default' : 'pointer',
          color: disabled ? T.dim : primary ? '#fff' : danger ? T.error : T.text,
          background: disabled
            ? 'transparent'
            : primary
              ? (hover ? T.brand : T.brand)
              : (hover ? T.layer2 : 'transparent'),
          border: `1px solid ${disabled ? T.border : primary ? 'transparent' : danger ? T.error : T.borderStrong}`,
          opacity: disabled ? 0.45 : 1,
          outline: focus ? `2px solid ${T.brand}` : 'none',
          outlineOffset: 2,
          transition: 'background 120ms ease, border-color 120ms ease',
          display: 'inline-flex',
          alignItems: 'center',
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
          borderRadius: 9,
          background: T.layer,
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
            height: 24,
            padding: '0 10px',
            borderRadius: 7,
            border: 'none',
            fontSize: 12,
            cursor: disabled ? 'default' : 'pointer',
            color: active ? T.text : T.dim,
            background: active ? T.layer2 : 'transparent',
            boxShadow: active ? `inset 0 0 0 1px ${T.borderStrong}` : 'none',
            fontWeight: active ? 500 : 400,
            transition: 'background 120ms ease',
          },
        }, mode.label);
      }));
    }

    /** 状态徽标：一个小色点 + 文案。 */
    function Badge({ tone, children }) {
      const color = tone === 'error' ? T.error : tone === 'warn' ? T.warn : tone === 'ok' ? T.ok : T.dim;
      return h('span', {
        style: {
          display: 'inline-flex',
          alignItems: 'center',
          gap: 6,
          fontSize: 12,
          color,
          whiteSpace: 'nowrap',
        },
      },
      h('span', { style: { width: 6, height: 6, borderRadius: 999, background: color, flex: 'none' } }),
      children);
    }

    /** 元信息行：`值 · 值 · 值`。 */
    function Meta({ items }) {
      return h('div', {
        style: { display: 'flex', flexWrap: 'wrap', gap: '4px 10px', fontSize: 11, color: T.dim, lineHeight: '16px' },
      }, items.filter(Boolean).map((item, index) => h('span', {
        key: String(index),
        style: { display: 'inline-flex', alignItems: 'center', gap: 10 },
      }, index > 0 ? h('span', { style: { opacity: 0.5 } }, '·') : null, item)));
    }

    // ── 业务组件 ───────────────────────────────────────────────────────────

    /** 一张工作区卡片。 */
    function WorkspaceCard({ row, status, busy, onMode, onAction }) {
      const runtime = row.runtime ?? {};
      const job = row.job ?? {};
      const config = row.config ?? {};
      const running = job.running === true;
      const tone = running ? 'warn' : runtime.degraded ? 'error' : status?.tone ?? (runtime.lastError ? 'warn' : 'dim');
      const label = running
        ? (job.kind === 'build' ? '建索引中' : '同步中')
        : runtime.degraded
          ? '已降级'
          : status?.label ?? (runtime.lastError ? '有错误' : '未检测');

      return h('div', {
        style: {
          border: `1px solid ${T.border}`,
          borderRadius: 12,
          padding: 16,
          background: T.layer,
          display: 'flex',
          flexDirection: 'column',
          gap: 10,
        },
      },
      // 标题行：名字 + 状态
      h('div', { style: { display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' } },
        h('div', { style: { minWidth: 0, flex: '1 1 200px' } },
          h('div', { style: { fontSize: 14, fontWeight: 600, color: T.text, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, baseName(row.root)),
          h('div', { title: row.root, style: { fontSize: 11, color: T.dim, marginTop: 2, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, shortenPath(row.root)),
        ),
        h(Badge, { tone }, label),
      ),

      // 元信息
      h(Meta, {
        items: [
          config.mode === 'auto' ? '自动同步' : config.mode === 'manual' ? '仅工具' : '已关闭',
          config.shared === true ? '索引随仓库' : '索引本机',
          `预算 ${money(config.dailyBudgetYuan)}/天`,
          `单回合 ≤ ${config.maxFilesPerTurn ?? 8} 个`,
          runtime.lastSyncAt !== undefined ? `上次同步 ${shortTime(runtime.lastSyncAt)}` : undefined,
        ],
      }),

      // 状态明细（只在有问题或刚检测完时占一行）
      status?.detail !== undefined || runtime.lastError !== undefined
        ? h('div', {
          style: {
            fontSize: 11,
            lineHeight: '16px',
            color: runtime.lastError !== undefined && status?.tone !== 'ok' ? T.warn : T.dim,
            background: T.layer2,
            borderRadius: 8,
            padding: '6px 10px',
            wordBreak: 'break-word',
          },
        }, status?.detail ?? runtime.lastError)
        : null,

      job.text !== undefined && job.text !== '' && !running
        ? h('div', {
          style: {
            fontSize: 11,
            lineHeight: '16px',
            color: job.ok ? T.ok : T.error,
            background: T.layer2,
            borderRadius: 8,
            padding: '6px 10px',
            maxHeight: 66,
            overflow: 'auto',
            whiteSpace: 'pre-wrap',
          },
        }, job.text.slice(-600))
        : null,

      // 操作行：左模式、右动作；窄容器自动换行
      h('div', { style: { display: 'flex', gap: 8, flexWrap: 'wrap', alignItems: 'center', marginTop: 2 } },
        h(Segmented, { value: config.mode ?? 'off', disabled: busy, onChange: (mode) => onMode(row.root, mode) }),
        h('div', { style: { flex: '1 1 12px' } }),
        h(Btn, { onClick: () => onAction('status', row.root), disabled: busy || running, title: '重新读取索引新鲜度' }, '检测'),
        h(Btn, { onClick: () => onAction('build', row.root), disabled: busy || running, title: '全量生成索引（花钱，首次用）' }, '建索引'),
        h(Btn, { onClick: () => onAction('sync', row.root), disabled: busy || running, tone: 'primary', title: '增量同步一次（花钱）' }, '同步'),
      ));
    }

    /** 空状态。 */
    function EmptyState({ canAdd, children }) {
      return h('div', {
        style: {
          border: `1px dashed ${T.borderStrong}`,
          borderRadius: 12,
          padding: '28px 20px',
          textAlign: 'center',
          color: T.dim,
          fontSize: 12,
          lineHeight: '20px',
        },
      },
      h('div', { style: { fontSize: 20, marginBottom: 6, opacity: 0.7 } }, '⌗'),
      h('div', { style: { color: T.text, fontSize: 13, marginBottom: 4 } }, '还没有启用索引的工作区'),
      h('div', null, '启用后，这个工作区的会话会多出三个只读工具，并用一条提示段引导模型先查索引。'),
      canAdd ? h('div', { style: { marginTop: 14 } }, children) : null);
    }

    /** 设置页的「索引」一节。 */
    function IdxSection() {
      const [state, setState] = useState(undefined);
      const [error, setError] = useState(undefined);
      const [notice, setNotice] = useState(undefined);
      const [busyRoot, setBusyRoot] = useState(undefined);
      const [statuses, setStatuses] = useState({});
      const [candidate, setCandidate] = useState('');
      const noticeTimer = useRef(undefined);

      /** 弹一条会自动消失的提示。 */
      const flash = useCallback((tone, text) => {
        setNotice({ tone, text });
        clearTimeout(noticeTimer.current);
        noticeTimer.current = setTimeout(() => setNotice(undefined), 6000);
      }, []);

      useEffect(() => () => clearTimeout(noticeTimer.current), []);

      /** 读一个根的状态并写进表。 */
      const loadStatus = useCallback(async (root) => {
        setStatuses((prev) => ({ ...prev, [root]: { checking: true } }));
        try {
          const data = await rpc('status', { root });
          if (data?.error !== undefined) {
            setStatuses((prev) => ({ ...prev, [root]: { tone: 'error', label: '不可用', detail: data.error } }));
            return;
          }
          const drift = Number(data.drift ?? 0);
          setStatuses((prev) => ({
            ...prev,
            [root]: {
              tone: data.status === 'CLEAN' ? 'ok' : 'warn',
              label: data.status,
              detail: drift > 0 ? `${data.srcKind} 后端 ｜ 漂移 ${drift} 个文件 ｜ 下一步：同步或先手动 idx sync` : `${data.srcKind} 后端 ｜ 与索引一致`,
            },
          }));
        } catch (cause) {
          setStatuses((prev) => ({ ...prev, [root]: { tone: 'error', label: '检测失败', detail: String(cause?.message ?? cause) } }));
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
          for (const row of (data?.workspaces ?? []).slice(0, 6)) void loadStatus(row.root);
        })();
      }, [refresh, loadStatus]);

      /** 有后台任务在跑时轮询一次（只轮询当前面板已知的根）。 */
      useEffect(() => {
        const running = (state?.workspaces ?? []).filter((row) => row.job?.running === true);
        if (running.length === 0) return undefined;
        const timer = setTimeout(() => { void refresh(); }, 1500);
        return () => clearTimeout(timer);
      }, [state, refresh]);

      /** 包一层：串行化操作，失败进提示。 */
      const act = useCallback(async (root, label, fn) => {
        setBusyRoot(root);
        try {
          const message = await fn();
          if (message !== undefined) flash('ok', message);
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

      const onAction = useCallback((action, root) => {
        void act(root, action === 'status' ? '检测' : action === 'build' ? '建索引' : '同步', async () => {
          if (action === 'status') { await loadStatus(root); return undefined; }
          if (action === 'build') {
            const data = await rpc('build', { root });
            if (data?.started !== true) return `没有启动：${data?.reason ?? '未知原因'}`;
            flash('ok', '已开始建索引，进度会显示在卡片里');
            return undefined;
          }
          const data = await rpc('syncNow', { root });
          await loadStatus(root);
          return `同步完成，约 ${money(data?.yuan ?? 0)}`;
        });
      }, [act, loadStatus, flash]);

      const addCandidate = useCallback(() => {
        if (candidate === '') return;
        const root = candidate;
        setCandidate('');
        void act(root, '添加工作区', async () => {
          await rpc('setMode', { root, patch: { mode: 'manual' } });
          void loadStatus(root);
          return '已添加，默认「仅工具」';
        });
      }, [candidate, act, loadStatus]);

      const rows = state?.workspaces ?? [];
      const known = useMemo(() => new Set(rows.map((row) => row.root)), [rows]);
      const candidates = useMemo(() => (state?.candidates ?? []).filter((root) => !known.has(root)), [state, known]);
      const busy = busyRoot !== undefined;

      const picker = h('div', { style: { display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap', justifyContent: 'center' } },
        h('select', {
          value: candidate,
          onChange: (event) => setCandidate(event.target.value),
          style: {
            height: 30, minWidth: 240, maxWidth: 420, flex: '1 1 240px',
            border: `1px solid ${T.borderStrong}`, borderRadius: 8,
            background: T.layer, color: T.text, fontSize: 12, padding: '0 8px',
            outline: 'none',
          },
        },
        h('option', { value: '' }, candidates.length === 0 ? '没有可添加的工作区' : '选择工作区…'),
        candidates.map((root) => h('option', { key: root, value: root }, shortenPath(root)))),
        h(Btn, { onClick: addCandidate, disabled: busy || candidate === '', tone: 'primary' }, '添加'),
      );

      if (state === undefined && error === undefined) {
        return h('div', { style: { padding: 24, color: T.dim, fontSize: 12 } }, '正在读取索引状态…');
      }

      return h('div', {
        style: {
          display: 'flex',
          flexDirection: 'column',
          gap: 14,
          padding: '2px 0 20px',
          maxWidth: 760,
          color: T.text,
          fontSize: 12,
        },
      },
      // 概览行
      h('div', { style: { display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap' } },
        h(Badge, { tone: state?.bin?.available ? 'ok' : 'error' }, state?.bin?.available ? 'idx 可执行' : 'idx 不可用'),
        h('span', { style: { color: T.dim, flex: '1 1 auto', minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }, title: state?.bin?.path }, state?.bin?.path ?? ''),
        h('span', { style: { color: T.dim, whiteSpace: 'nowrap' } }, `今日 ${money(state?.budgetToday?.spendYuan ?? 0)}`),
        h(Btn, { onClick: () => void refresh(), disabled: busy, title: '重新读取面板状态' }, '刷新'),
      ),

      notice !== undefined
        ? h('div', {
          role: 'status',
          style: {
            border: `1px solid ${notice.tone === 'error' ? T.error : T.ok}`,
            color: notice.tone === 'error' ? T.error : T.ok,
            borderRadius: 8,
            padding: '8px 12px',
            fontSize: 12,
            lineHeight: '18px',
          },
        }, notice.text)
        : null,

      error !== undefined
        ? h('div', {
          style: {
            border: `1px solid ${T.error}`, color: T.error, borderRadius: 8,
            padding: '10px 12px', fontSize: 12, lineHeight: '18px',
          },
        },
        h('div', { style: { marginBottom: 6 } }, `读取面板状态失败：${error}`),
        h(Btn, { onClick: () => void refresh() }, '重试'))
        : null,

      rows.length === 0
        ? h(EmptyState, { canAdd: candidates.length > 0 }, picker)
        : h('div', { style: { display: 'flex', flexDirection: 'column', gap: 10 } },
          rows.map((row) => h(WorkspaceCard, {
            key: row.root,
            row,
            status: statuses[row.root],
            busy: busyRoot === row.root,
            onMode,
            onAction,
          }))),

      rows.length > 0 && candidates.length > 0 ? picker : null,

      // 说明：常驻一行，不抢视线
      h('div', { style: { color: T.dim, fontSize: 11, lineHeight: '18px', marginTop: 2 } },
        '「自动」在每回合结束时按预算把索引追上代码；单飞，连续 3 次追不平会降级等你手动处理。',
        '「仅工具」只注册 idx_status / idx_read / idx_verify 与提示段。切换立即生效，无需重启。'),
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
    exports.__logic = { shortenPath, baseName, shortTime, money, MODES };
    return module.exports;
  },
});
