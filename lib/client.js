/**
 * dsh-idx —— client 半边（浏览器）。
 *
 * 手写 bundle：`window.__ModuleLoader__.load({ id, factory })`，factory 内只 `require`
 * 平台种子 `react`，与 `dsh-workspace-scope` 同形，不需要构建链。
 *
 * 落点：设置页 `settings.section` 的「索引」一节 —— 开关工作区、看状态与花费、
 * 一键建索引 / 立即同步。数据面是 `POST /api/idx/rpc`（host 半边逐请求鉴权）。
 *
 * @module dsh-idx/client
 */

window.__ModuleLoader__.load({
  id: 'dsh-idx',
  factory: (require) => {
    const module = { exports: {} };
    const exports = module.exports;

    const React = require('react');
    const { createElement: h, useCallback, useEffect, useMemo, useState } = React;

    /** RPC 路径必须与 host 半边一致。 */
    const RPC_PATH = '/api/idx/rpc';
    const RPC_TIMEOUT_MS = 30_000;

    const MODE_META = {
      off: { label: '关闭', hint: '不注册工具与提示段' },
      manual: { label: '仅工具', hint: '注册工具与提示段，不自动同步' },
      auto: { label: '自动', hint: '回合结束自动同步（受预算与单回合上限约束）' },
    };
    const MODE_ORDER = ['off', 'manual', 'auto'];

    const C = {
      text: 'var(--dsw-alias-label-primary)',
      dim: 'var(--dsw-alias-label-secondary)',
      border: 'var(--dsw-alias-border-l1)',
      layer: 'var(--dsw-alias-bg-layer-1)',
      layer2: 'var(--dsw-alias-bg-layer-2)',
      accent: 'var(--dsw-alias-brand-primary)',
      warn: 'var(--dsw-alias-state-warn-primary)',
      error: 'var(--dsw-alias-state-error-primary)',
      ok: 'var(--dsw-alias-state-success-primary)',
    };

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

    /** 把绝对路径缩成 `~/…`。 */
    function shortenPath(path) {
      if (typeof path !== 'string') return '';
      const home = localStorage.getItem('dsh-idx.home');
      if (typeof home === 'string' && home !== '' && path.startsWith(home)) return `~${path.slice(home.length)}`;
      return path;
    }

    /** 状态徽标。 */
    function Badge({ tone, children }) {
      const color = tone === 'error' ? C.error : tone === 'warn' ? C.warn : tone === 'ok' ? C.ok : C.dim;
      return h('span', {
        style: {
          border: `1px solid ${color}`,
          color,
          borderRadius: 999,
          padding: '1px 8px',
          fontSize: 11,
          lineHeight: '16px',
          whiteSpace: 'nowrap',
        },
      }, children);
    }

    /** 一个小按钮。 */
    function Button({ children, onClick, disabled, tone }) {
      return h('button', {
        type: 'button',
        onClick,
        disabled,
        style: {
          border: `1px solid ${C.border}`,
          background: tone === 'primary' ? C.layer2 : 'transparent',
          color: disabled ? C.dim : C.text,
          borderRadius: 6,
          padding: '2px 10px',
          fontSize: 12,
          cursor: disabled ? 'default' : 'pointer',
        },
      }, children);
    }

    /** 一行工作区。 */
    function WorkspaceRow({ row, busy, onMode, onAction }) {
      const runtime = row.runtime ?? {};
      const job = row.job ?? {};
      const mode = row.config?.mode ?? 'off';
      const tone = job.running ? 'warn' : runtime.degraded ? 'error' : runtime.lastError ? 'warn' : runtime.lastStatus === 'CLEAN' ? 'ok' : 'dim';
      const label = job.running
        ? `${job.kind === 'build' ? '建索引' : '同步'}中…`
        : runtime.degraded
          ? '已降级'
          : runtime.lastError
            ? '有错误'
            : runtime.lastStatus ?? '未知';

      return h('div', {
        style: {
          display: 'grid',
          gridTemplateColumns: 'minmax(220px, 1fr) 120px 150px auto',
          gap: 12,
          alignItems: 'center',
          padding: '8px 0',
          borderTop: `1px solid ${C.border}`,
        },
      },
      h('div', { title: row.root, style: { minWidth: 0 } },
        h('div', { style: { color: C.text, fontSize: 13, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, shortenPath(row.root)),
        h('div', { style: { color: C.dim, fontSize: 11, marginTop: 2 } },
          `${row.config?.shared === true ? '随仓库' : '本机'} ｜ 今日上限 ¥${Number(row.config?.dailyBudgetYuan ?? 0).toFixed(2)} ｜ 单回合上限 ${row.config?.maxFilesPerTurn ?? '—'} 个`),
      ),
      h('select', {
        value: mode,
        disabled: busy,
        onChange: (event) => onMode(row.root, event.target.value),
        style: {
          border: `1px solid ${C.border}`,
          background: C.layer,
          color: C.text,
          borderRadius: 6,
          padding: '3px 6px',
          fontSize: 12,
        },
      }, MODE_ORDER.map((value) => h('option', { key: value, value }, MODE_META[value].label))),
      h('div', { style: { display: 'flex', flexDirection: 'column', gap: 2 } },
        h(Badge, { tone }, label),
        runtime.lastSyncAt !== undefined
          ? h('span', { style: { color: C.dim, fontSize: 11 } }, `上次同步 ${runtime.lastSyncAt.slice(11, 16)}`)
          : null,
        runtime.lastError !== undefined && !runtime.degraded
          ? h('span', { title: runtime.lastError, style: { color: C.dim, fontSize: 11, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } }, runtime.lastError)
          : null,
      ),
      h('div', { style: { display: 'flex', gap: 6, justifyContent: 'flex-end' } },
        h(Button, { onClick: () => onAction('status', row.root), disabled: busy }, '状态'),
        h(Button, { onClick: () => onAction('build', row.root), disabled: busy || job.running }, '建索引'),
        h(Button, { onClick: () => onAction('sync', row.root), disabled: busy || job.running, tone: 'primary' }, '立即同步'),
      ));
    }

    /** 设置页的「索引」一节。 */
    function IdxSection() {
      const [state, setState] = useState(undefined);
      const [error, setError] = useState(undefined);
      const [notice, setNotice] = useState(undefined);
      const [busy, setBusy] = useState(false);
      const [detail, setDetail] = useState(undefined);
      const [candidate, setCandidate] = useState('');

      const refresh = useCallback(async () => {
        try {
          const data = await rpc('state');
          if (typeof data?.home === 'string') localStorage.setItem('dsh-idx.home', data.home);
          setState(data);
          setError(undefined);
        } catch (cause) {
          setError(String(cause?.message ?? cause));
        }
      }, []);

      useEffect(() => {
        void refresh();
      }, [refresh]);

      const run = useCallback(async (fn, label) => {
        setBusy(true);
        setNotice(undefined);
        try {
          const message = await fn();
          if (message !== undefined) setNotice(message);
          await refresh();
        } catch (cause) {
          setNotice(`${label}失败：${String(cause?.message ?? cause)}`);
        } finally {
          setBusy(false);
        }
      }, [refresh]);

      const onMode = useCallback((root, mode) => {
        void run(async () => {
          const patch = { mode };
          if (mode === 'auto') patch.shared = false;
          await rpc('setMode', { root, patch });
          return `已切换到「${MODE_META[mode].label}」`;
        }, '切换模式');
      }, [run]);

      const onAction = useCallback((action, root) => {
        void run(async () => {
          if (action === 'status') {
            const data = await rpc('status', { root });
            setDetail(`${shortenPath(root)}：${data.status ?? data.error}（漂移 ${data.drift ?? '—'}）`);
            return undefined;
          }
          if (action === 'build') {
            const data = await rpc('build', { root });
            if (data?.started !== true) return `没有启动：${data?.reason ?? '未知原因'}`;
            return '已开始建索引（后台跑，完成前不必等）';
          }
          const data = await rpc('syncNow', { root });
          return `同步完成，约 ¥${Number(data?.yuan ?? 0).toFixed(4)}`;
        }, '操作');
      }, [run]);

      const addCandidate = useCallback(() => {
        if (candidate === '') return;
        void run(async () => {
          await rpc('setMode', { root: candidate, patch: { mode: 'manual' } });
          setCandidate('');
          return '已添加（默认「仅工具」）';
        }, '添加工作区');
      }, [candidate, run]);

      const rows = state?.workspaces ?? [];
      const candidates = useMemo(() => {
        const known = new Set(rows.map((row) => row.root));
        return (state?.candidates ?? []).filter((root) => !known.has(root));
      }, [rows, state]);

      if (state === undefined && error === undefined) {
        return h('div', { style: { padding: 16, color: C.dim, fontSize: 13 } }, '正在读取索引状态…');
      }

      return h('div', { style: { display: 'flex', flexDirection: 'column', gap: 12, padding: '4px 0 16px' } },
        h('div', { style: { display: 'flex', gap: 16, alignItems: 'baseline', flexWrap: 'wrap' } },
          h('div', { style: { color: C.dim, fontSize: 12 } }, `idx：${state?.bin?.path ?? '—'}`),
          h(Badge, { tone: state?.bin?.available ? 'ok' : 'error' }, state?.bin?.available ? '可执行' : '不可执行'),
          h('div', { style: { color: C.dim, fontSize: 12 } }, `今日花费 ≈ ¥${Number(state?.budgetToday?.spendYuan ?? 0).toFixed(4)}`),
          h('div', { style: { color: C.dim, fontSize: 12 } }, `配置：${shortenPath(state?.configPath ?? '')}`),
          h('div', { style: { flex: 1 } }),
          h(Button, { onClick: () => void refresh(), disabled: busy }, '刷新'),
        ),

        error !== undefined ? h('div', { style: { color: C.error, fontSize: 12 } }, error) : null,
        notice !== undefined ? h('div', { style: { color: C.text, fontSize: 12 } }, notice) : null,
        detail !== undefined ? h('div', { style: { color: C.dim, fontSize: 12 } }, detail) : null,

        h('div', { style: { display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' } },
          h('select', {
            value: candidate,
            onChange: (event) => setCandidate(event.target.value),
            style: {
              border: `1px solid ${C.border}`, background: C.layer, color: C.text,
              borderRadius: 6, padding: '3px 6px', fontSize: 12, minWidth: 260, maxWidth: 520,
            },
          },
          h('option', { value: '' }, '选择要启用的工作区…'),
          candidates.map((root) => h('option', { key: root, value: root }, shortenPath(root)))),
          h(Button, { onClick: addCandidate, disabled: busy || candidate === '' }, '添加'),
        ),

        rows.length === 0
          ? h('div', { style: { color: C.dim, fontSize: 13, padding: '12px 0' } }, '还没有启用任何工作区。从上面挑一个，或手改配置。')
          : h('div', null, rows.map((row) => h(WorkspaceRow, { key: row.root, row, busy, onMode, onAction }))),

        h('div', { style: { color: C.dim, fontSize: 11, lineHeight: '18px' } },
          '「自动」= 每回合结束时按预算把索引追上代码（单飞、连续 3 次追不平会降级）。',
          '「仅工具」= 只注册 idx_status / idx_read / idx_verify 与提示段。',
          '切换立即生效，不需要重启。'),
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
    exports.__logic = { shortenPath, MODE_META, MODE_ORDER };
    return module.exports;
  },
});
