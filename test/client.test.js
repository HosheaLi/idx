import { test } from 'node:test';
import assert from 'node:assert/strict';

/**
 * client 半边是浏览器 bundle：用最小 window / react 替身把它加载起来，
 * 只测 `__logic` 里的纯函数（渲染本身靠真机截图验收）。
 */
/** 模块只会在第一次 import 时执行，所以这里把结果记住，避免第二个用例拿到 undefined。 */
let clientModule;

async function loadClient() {
  if (clientModule !== undefined) return clientModule;
  const reactStub = {
    createElement: () => null,
    useState: () => [undefined, () => {}],
    useEffect: () => {},
    useCallback: (fn) => fn,
    useMemo: (fn) => fn(),
    useRef: () => ({ current: undefined }),
  };
  let captured;
  globalThis.window = {
    __ModuleLoader__: {
      load: ({ factory }) => {
        captured = factory((id) => (id === 'react' ? reactStub : {}));
      },
    },
  };
  globalThis.localStorage = {
    getItem: () => '/Users/x',
    setItem: () => {},
  };
  await import('../lib/client.js');
  clientModule = captured;
  return clientModule;
}

test('client __logic：路径、时间、金额的显示口径', async () => {
  const mod = await loadClient();
  const { baseName, money, shortTime, shortenPath, MODES } = mod.__logic;

  assert.equal(baseName('/Users/x/code/proj'), 'proj');
  assert.equal(baseName('/'), '/');
  assert.equal(shortenPath('/Users/x/code/proj'), '~/code/proj');
  assert.equal(shortTime('2026-11-13T16:02:00.000Z'), '16:02');
  assert.equal(shortTime(undefined), undefined);

  assert.equal(money(0), '¥0.00');
  assert.equal(money(0.004), '<¥0.01');
  assert.equal(money(1.239), '¥1.24');

  assert.deepEqual(MODES.map((m) => m.value), ['off', 'manual', 'auto']);
});

test('client __logic：今日动态汇总（次数 / 花费 / 文件数 / 失败数）', async () => {
  const mod = await loadClient();
  const { summarizeLog } = mod.__logic;
  assert.deepEqual(summarizeLog(undefined), { count: 0, yuan: 0, files: 0, fails: 0 });
  assert.deepEqual(summarizeLog([
    { ok: true, yuan: 0.01, files: 2 },
    { ok: false, files: 0 },
    { ok: true, yuan: 0.02, files: 3 },
  ]), { count: 3, yuan: 0.03, files: 5, fails: 1 });
});
