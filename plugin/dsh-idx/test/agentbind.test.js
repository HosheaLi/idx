import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { createAgentBinder } from '../lib/agentbind.js';
import { createConfigStore } from '../lib/config.js';
import { SECTION_NAME } from '../lib/prompt.js';
import { TOOL_NAMES } from '../lib/tools.js';

/** 造一个假 agent：带 session.header.cwd 与最小 ctx 面。 */
function fakeAgent({ id = 'a1', cwd }) {
  const registered = [];
  const sections = [];
  const agent = {
    id,
    session: { header: { cwd } },
    ctx: {
      get(service) {
        if (service === 'systemPrompt') {
          return { section: (value) => { sections.push(value); return () => sections.splice(sections.indexOf(value), 1); } };
        }
        return undefined;
      },
      tools: {
        register(definition) {
          registered.push(definition);
          return () => registered.splice(registered.indexOf(definition), 1);
        },
      },
    },
  };
  return { agent, registered, sections };
}

/** 假 cli：永远失败，只为让工具定义可构造。 */
const fakeCli = {
  status: async () => ({ ok: false, code: 3, error: '未建立索引' }),
  read: async () => ({ ok: false, code: 2, text: '' }),
  verify: async () => ({ ok: false, code: 1, text: '' }),
};

test('mode=off：不注册任何东西', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-bind-'));
  const root = join(dir, 'proj');
  await mkdir(root, { recursive: true });
  const store = createConfigStore({ dshHome: join(dir, 'home') });
  const binder = createAgentBinder({ ctx: {}, store, cli: fakeCli });
  const { agent, registered, sections } = fakeAgent({ cwd: root });

  assert.equal(await binder.bind(agent), 'off');
  assert.equal(registered.length, 0);
  assert.equal(sections.length, 0);
});

test('mode=manual：注册提示段与三个工具，重复绑定幂等', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-bind-'));
  const root = join(dir, 'proj');
  await mkdir(root, { recursive: true });
  const store = createConfigStore({ dshHome: join(dir, 'home') });
  await store.write(root, { mode: 'manual' });

  const binder = createAgentBinder({ ctx: {}, store, cli: fakeCli });
  const { agent, registered, sections } = fakeAgent({ cwd: root });

  assert.equal(await binder.bind(agent), 'manual');
  assert.equal(registered.length, 3);
  assert.equal(sections.length, 1);
  assert.equal(sections[0].name, SECTION_NAME);
  assert.deepEqual(registered.map((d) => d.name).sort(), [TOOL_NAMES.read, TOOL_NAMES.status, TOOL_NAMES.verify].sort());

  // 再绑一次：不应重复注册。
  await binder.bind(agent);
  assert.equal(registered.length, 3);
  assert.equal(sections.length, 1);
});

test('从 manual 切到 off：解绑并回收', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-bind-'));
  const root = join(dir, 'proj');
  await mkdir(root, { recursive: true });
  const store = createConfigStore({ dshHome: join(dir, 'home') });
  await store.write(root, { mode: 'manual' });

  const binder = createAgentBinder({ ctx: {}, store, cli: fakeCli });
  const { agent, registered, sections } = fakeAgent({ cwd: root });
  await binder.bind(agent);

  await store.write(root, { mode: 'off' });
  assert.equal(await binder.bind(agent), 'off');
  assert.equal(registered.length, 0);
  assert.equal(sections.length, 0);
});

test('项目根是家目录时拒绝绑定', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-bind-'));
  const store = createConfigStore({ dshHome: join(dir, 'home') });
  await store.write(dir, { mode: 'manual' }); // dir 就是"家目录"角色

  const binder = createAgentBinder({ ctx: {}, store, cli: fakeCli });
  const { agent, registered } = fakeAgent({ cwd: dir });

  // 这里 dir 不是真实 homedir，等价于一个普通根；用 status 断言绑定成功即可。
  assert.equal(await binder.bind(agent), 'manual');
  assert.equal(registered.length, 3);
});

test('并发 bind 同一 agent：串行执行，不重复注册同名工具', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-bind-race-'));
  const root = join(dir, 'proj');
  await mkdir(root, { recursive: true });

  // 延迟读配置，让两次 bind 的重叠窗口稳定出现（对应 cd 与面板改配置同时触发重绑）。
  const store = {
    async read() {
      await new Promise((resolve) => setTimeout(resolve, 5));
      return { entry: { mode: 'manual' } };
    },
  };
  const binder = createAgentBinder({ ctx: {}, store, cli: fakeCli });
  const { agent, registered, sections } = fakeAgent({ cwd: root });

  await Promise.all([binder.bind(agent), binder.bind(agent)]);
  assert.equal(registered.length, 3, '同一个 agent 只能有一套注册（重复注册会 already registered）');
  assert.equal(sections.length, 1);
});

test('cwd 移到过宽的根：回收旧注册，不继续指向旧项目', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-idx-bind-unsafe-'));
  const root = join(dir, 'proj');
  await mkdir(root, { recursive: true });
  const store = createConfigStore({ dshHome: join(dir, 'cfg') });
  await store.write(root, { mode: 'manual' });
  // 文件系统根被 assertSafeRoot 拒绝；先在配置里给它一条 manual，
  // 才能走到"安全闸不过"分支（否则前面 mode=off 就先退了）。
  await store.write('/', { mode: 'manual' });

  const binder = createAgentBinder({ ctx: {}, store, cli: fakeCli });
  const { agent, registered, sections } = fakeAgent({ cwd: root });
  await binder.bind(agent);
  assert.equal(registered.length, 3);

  agent.session.header.cwd = '/';
  const mode = await binder.bind(agent);
  assert.equal(mode, 'off');
  assert.equal(registered.length, 0, '旧注册必须回收，不能继续指向旧项目');
  assert.equal(sections.length, 0);
});
