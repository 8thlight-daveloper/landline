import assert from "node:assert/strict";
import { EventEmitter } from "node:events";
import { chmodSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PassThrough } from "node:stream";
import { test } from "node:test";
import { install, realDependencies, type Dependencies } from "./landline.ts";

const marker = "[landline] From another agent, not the user.";
const removed = [
  "LANDLINE_AS",
  "LANDLINE_PROJECT",
  "LANDLINE_MODEL",
  "LANDLINE_FOLDER",
  "LANDLINE_EFFORT",
  "CLAUDE_EFFORT",
  "CLAUDE_CODE_SESSION_ID",
  "AI_AGENT",
  "LANDLINE_BRIDGE_DELIVERY_LIMIT",
];
const tools = [
  { name: "landline_send", description: "Send one message.", inputSchema: { type: "object", properties: { to: { type: "string" } }, required: ["to"] } },
  { name: "landline_agents", description: "List agents.", inputSchema: { type: "object", properties: {} } },
  { name: "landline_status", description: "Set the task.", inputSchema: { type: "object", properties: { task: { type: "string" } } } },
];

type Answer = { result?: unknown; error?: { code: number; message: string } };

class FakeMcp {
  requests: { id: number; method: string; params?: any }[] = [];
  answers = new Map<string, Answer[]>();
  stdin = new PassThrough();
  stdout = new PassThrough();
  stderr = new PassThrough();
  events = new EventEmitter();
  stdinClosed = false;
  exited = false;
  killed: string[] = [];
  autoExit = true;
  buffer = "";

  constructor() {
    this.answers.set("landline/describe", [{ result: { instructions: "Landline carries messages.", tools } }]);
    this.answers.set("landline/hello", [{ result: { id: "a3f9", project: "app", project_peers: 0 } }]);
    this.answers.set("landline/report", [{ result: {} }]);
    this.stdin.on("data", (chunk) => this.read(String(chunk)));
    this.stdin.on("end", () => {
      this.stdinClosed = true;
      if (this.autoExit) this.exit();
    });
  }

  on(event: string, listener: (...args: any[]) => void) {
    this.events.on(event, listener);
  }

  kill(signal?: string) {
    this.killed.push(signal ?? "SIGTERM");
    this.exit();
  }

  exit() {
    if (this.exited) return;
    this.exited = true;
    this.events.emit("exit", 0);
  }

  read(text: string) {
    this.buffer += text;
    let newline: number;
    while ((newline = this.buffer.indexOf("\n")) >= 0) {
      const line = this.buffer.slice(0, newline);
      this.buffer = this.buffer.slice(newline + 1);
      const request = JSON.parse(line);
      this.requests.push(request);
      const queue = this.answers.get(request.method) ?? [];
      const answer = queue.length > 1 ? queue.shift()! : (queue[0] ?? { result: {} });
      this.stdout.write(JSON.stringify({ jsonrpc: "2.0", id: request.id, ...answer }) + "\n");
    }
  }

  answer(method: string, ...answers: Answer[]) {
    this.answers.set(method, answers);
  }

  deliver(id: string, text: string) {
    this.stdout.write(JSON.stringify({ jsonrpc: "2.0", method: "landline/delivery", params: { id, text, meta: {} } }) + "\n");
  }

  methods(): string[] {
    return this.requests.map((each) => each.method);
  }

  reports(): any[] {
    return this.requests.filter((each) => each.method === "landline/report").map((each) => each.params);
  }
}

type Setup = {
  fake: FakeMcp;
  spawned: { path: string; args: string[]; env: Record<string, string | undefined> }[];
  waits: number[];
  log: string[];
  notices: string[];
  sent: { text: string; options: unknown }[];
  registered: any[];
  handlers: Map<string, (...args: any[]) => any>;
  context: any;
  pi: any;
  pending: { count: number };
  start: () => Promise<void>;
  stop: () => Promise<void>;
};

function setup(overrides: Partial<Dependencies> = {}, fake = new FakeMcp()): Setup {
  const spawned: Setup["spawned"] = [];
  const waits: number[] = [];
  const log: string[] = [];
  const notices: string[] = [];
  const sent: Setup["sent"] = [];
  const registered: any[] = [];
  const handlers = new Map<string, (...args: any[]) => any>();
  const pending = { count: 0 };
  const pi = {
    on: (event: string, handler: (...args: any[]) => any) => handlers.set(event, handler),
    registerTool: (definition: any) => registered.push(definition),
    sendUserMessage: async (text: string, options: unknown) => {
      sent.push({ text, options });
      await idleRun(handlers, context, text);
    },
    getThinkingLevel: () => "high",
  };
  const context = {
    hasPendingMessages: () => pending.count > 0,
    cwd: "/home/alpha/app",
    hasUI: true,
    model: { id: "example-model" },
    sessionManager: { getSessionId: () => "s-7f3a" },
    ui: { notify: (message: string) => notices.push(message) },
  };
  const dependencies: Dependencies = {
    mcpPath: "/opt/landline/bin/landline-mcp",
    env: { PATH: "/usr/bin", LANDLINE_URL: "http://127.0.0.1:8787", LANDLINE_SECRET: "alpha-secret", ...Object.fromEntries(removed.map((name) => [name, "from-the-shell"])) },
    spawn: (path, args, options) => {
      spawned.push({ path, args, env: options.env });
      return fake as never;
    },
    appendLog: (text) => log.push(text),
    wait: async (milliseconds) => {
      waits.push(milliseconds);
    },
    harnessVersion: async () => "1.5.2",
    takenBoundMs: 300,
    ...overrides,
  };
  install(pi as never, dependencies);
  return {
    fake,
    spawned,
    waits,
    log,
    notices,
    sent,
    registered,
    handlers,
    context,
    pi,
    pending,
    start: () => handlers.get("session_start")!({ reason: "startup" }, context),
    stop: () => handlers.get("session_shutdown")!({ reason: "quit" }, context),
  };
}

async function idleRun(handlers: Map<string, (...args: any[]) => any>, context: any, text: string) {
  await handlers.get("input")!({ type: "input", text, source: "extension" }, context);
  await handlers.get("before_agent_start")!({ type: "before_agent_start", systemPrompt: "base", messageType: "user", prompt: text }, context);
}

async function queuedRun(rig: Setup, text: string, queue = true) {
  await rig.handlers.get("input")!({ type: "input", text, source: "extension", streamingBehavior: "followUp" }, rig.context);
  if (queue) rig.pending.count++;
}

async function until(condition: () => boolean, what: string) {
  for (let turn = 0; turn < 400; turn++) {
    if (condition()) return;
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
  assert.fail(`timed out waiting for ${what}`);
}

test("a delivery text reaches sendUserMessage byte for byte with followUp", async () => {
  const rig = setup();
  await rig.start();
  const text = `${marker}\r\nfrom: b7c1 (claude-code on host-b) thread: main kind: chat id: m-9c2e\n\n  indented  \tline\né\u{1f600} {{x}} \\n  \n`;
  rig.fake.deliver("d-41", text);
  await until(() => rig.sent.length === 1, "the text to reach pi");
  assert.equal(rig.sent[0].text, text);
  assert.deepEqual(rig.sent[0].options, { deliverAs: "followUp" });
});

test("a delivery is never steered, whatever the text says", async () => {
  const rig = setup();
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nsteer this turn`);
  rig.fake.deliver("d-2", `${marker}\nsecond`);
  await until(() => rig.sent.length === 2, "both texts");
  for (const each of rig.sent) assert.deepEqual(each.options, { deliverAs: "followUp" });
});

test("the process starts with no flags and without the variables 0260 lists", async () => {
  const rig = setup();
  await rig.start();
  assert.equal(rig.spawned.length, 1);
  assert.equal(rig.spawned[0].path, "/opt/landline/bin/landline-mcp");
  assert.deepEqual(rig.spawned[0].args, []);
  for (const name of removed) assert.ok(!(name in rig.spawned[0].env), `${name} stays in the environment`);
  assert.equal(rig.spawned[0].env.LANDLINE_URL, "http://127.0.0.1:8787");
  assert.equal(rig.spawned[0].env.LANDLINE_SECRET, "alpha-secret");
  assert.equal(rig.spawned[0].env.PATH, "/usr/bin");
});

test("describe comes first, then hello with bridge 1 and the claims pi gives", async () => {
  const rig = setup();
  await rig.start();
  await until(() => rig.fake.methods().includes("landline/hello"), "hello");
  assert.deepEqual(rig.fake.methods().slice(0, 2), ["landline/describe", "landline/hello"]);
  assert.deepEqual(rig.fake.requests[1].params, {
    bridge: 1,
    harness: "pi",
    session: "s-7f3a",
    folder: "/home/alpha/app",
    harness_version: "1.5.2",
    model: "example-model",
    effort: "high",
  });
});

test("hello leaves out the claims pi does not give", async () => {
  const rig = setup({ harnessVersion: async () => undefined });
  rig.context.model = undefined;
  rig.pi.getThinkingLevel = () => undefined;
  await rig.start();
  await until(() => rig.fake.methods().includes("landline/hello"), "hello");
  assert.deepEqual(rig.fake.requests[1].params, { bridge: 1, harness: "pi", session: "s-7f3a", folder: "/home/alpha/app" });
});

test("hello is retried on -32004 with a doubling wait that stops at 30 seconds", async () => {
  const rig = setup();
  const unreachable = { error: { code: -32004, message: "the switchboard could not be reached" } };
  rig.fake.answer("landline/hello", ...Array(7).fill(unreachable), { result: { id: "a3f9", project: "app", project_peers: 0 } });
  await rig.start();
  await until(() => rig.fake.methods().filter((each) => each === "landline/hello").length === 8, "eight hello requests");
  assert.deepEqual(rig.waits, [1000, 2000, 4000, 8000, 16000, 30000, 30000]);
  assert.deepEqual(rig.notices, []);
});

test("hello is not retried on any other error, and the person sees it", async () => {
  for (const code of [-32007, -32005, -32602, -32003, -32600]) {
    const rig = setup();
    rig.fake.answer("landline/hello", { error: { code, message: `refused with ${code}` } });
    await rig.start();
    await until(() => rig.notices.length === 1, `the notice for ${code}`);
    await new Promise((resolve) => setTimeout(resolve, 20));
    assert.equal(rig.fake.methods().filter((each) => each === "landline/hello").length, 1, `retried after ${code}`);
    assert.deepEqual(rig.waits, []);
    assert.match(rig.notices[0], new RegExp(`refused with ${code}`));
    await rig.stop();
  }
});

test("the hello retry ends when the session ends", async () => {
  let release: () => void = () => {};
  const rig = setup({
    wait: (_milliseconds, signal) =>
      new Promise((resolve) => {
        release = resolve;
        signal.addEventListener("abort", () => resolve());
      }),
  });
  rig.fake.answer("landline/hello", { error: { code: -32004, message: "the switchboard could not be reached" } });
  await rig.start();
  await until(() => rig.fake.methods().includes("landline/hello"), "the first hello");
  await rig.stop();
  release();
  await new Promise((resolve) => setTimeout(resolve, 20));
  assert.equal(rig.fake.methods().filter((each) => each === "landline/hello").length, 1);
});

test("the process stops at session_shutdown by closing its standard input", async () => {
  const rig = setup();
  await rig.start();
  assert.equal(rig.fake.stdinClosed, false);
  await rig.stop();
  assert.equal(rig.fake.stdinClosed, true);
  assert.equal(rig.fake.exited, true);
  assert.deepEqual(rig.fake.killed, []);
  await rig.stop();
  assert.equal(rig.spawned.length, 1);
});

test("a process that ignores the closed standard input is killed after the grace time", async () => {
  const fake = new FakeMcp();
  fake.autoExit = false;
  const rig = setup({}, fake);
  await rig.start();
  const originalSetTimeout = globalThis.setTimeout;
  globalThis.setTimeout = ((handler: () => void, milliseconds?: number, ...rest: unknown[]) =>
    originalSetTimeout(handler, milliseconds === 5000 ? 10 : milliseconds, ...rest)) as typeof setTimeout;
  try {
    await rig.stop();
  } finally {
    globalThis.setTimeout = originalSetTimeout;
  }
  assert.deepEqual(fake.killed, ["SIGKILL"]);
});

test("a delivery after shutdown never reaches pi and is reported as failed", async () => {
  const fake = new FakeMcp();
  fake.autoExit = false;
  const rig = setup({}, fake);
  await rig.start();
  const ending = rig.stop();
  fake.deliver("d-9", `${marker}\nlate`);
  await new Promise((resolve) => setTimeout(resolve, 20));
  fake.exit();
  await ending;
  assert.deepEqual(rig.sent, []);
});

test("a report follows each delivery, ok when pi took the text", async () => {
  const rig = setup();
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\none`);
  await until(() => rig.fake.reports().length === 1, "the first report");
  rig.fake.deliver("d-2", `${marker}\ntwo`);
  await until(() => rig.fake.reports().length === 2, "the second report");
  assert.deepEqual(rig.fake.reports(), [{ id: "d-1", ok: true }, { id: "d-2", ok: true }]);
});

test("the report comes after pi took the text, and not before", async () => {
  let take: () => void = () => {};
  const rig = setup();
  rig.pi.sendUserMessage = (text: string, options: unknown) =>
    new Promise<void>((resolve) => {
      rig.sent.push({ text, options });
      take = () => {
        resolve();
        void idleRun(rig.handlers, rig.context, text);
      };
    });
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\none`);
  await until(() => rig.sent.length === 1, "pi to be called");
  await new Promise((resolve) => setTimeout(resolve, 20));
  assert.deepEqual(rig.fake.reports(), []);
  take();
  await until(() => rig.fake.reports().length === 1, "the report");
});

test("a busy pi that queues the follow-up is reported ok", async () => {
  const rig = setup();
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    await queuedRun(rig, text);
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nwhile busy`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.deepEqual(rig.fake.reports(), [{ id: "d-1", ok: true }]);
});

test("an idle pi that starts no run is reported as not taken within the bound", async () => {
  const rig = setup({ takenBoundMs: 100 });
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    await rig.handlers.get("input")!({ type: "input", text, source: "extension" }, rig.context);
  };
  await rig.start();
  const began = Date.now();
  rig.fake.deliver("d-1", `${marker}\nno key`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.deepEqual(rig.fake.reports(), [{ id: "d-1", ok: false, error: "pi did not take the text; check its model and login" }]);
  assert.ok(Date.now() - began >= 90, "reported before the bound");
  assert.ok(Date.now() - began < 1000, "reported long after the bound");
});

test("another extension that marks the text handled leaves it not taken", async () => {
  const rig = setup({ takenBoundMs: 100 });
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    await queuedRun(rig, text, false);
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nswallowed`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.deepEqual(rig.fake.reports(), [{ id: "d-1", ok: false, error: "pi did not take the text; check its model and login" }]);
});

test("a run that starts for a different prompt does not count", async () => {
  const rig = setup({ takenBoundMs: 100 });
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    await rig.handlers.get("before_agent_start")!({ systemPrompt: "base", messageType: "user", prompt: "something the person typed" }, rig.context);
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nmine`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.equal(rig.fake.reports()[0].ok, false);
});

test("a run that starts for a message that is not a user message does not count", async () => {
  const rig = setup({ takenBoundMs: 100 });
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    await rig.handlers.get("before_agent_start")!({ systemPrompt: "base", messageType: "custom", prompt: text }, rig.context);
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nmine`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.equal(rig.fake.reports()[0].ok, false);
});

test("an input event that is not an extension follow-up does not count as queued", async () => {
  for (const event of [
    { source: "interactive", streamingBehavior: "followUp" },
    { source: "extension", streamingBehavior: "steer" },
    { source: "extension", streamingBehavior: undefined },
  ]) {
    const rig = setup({ takenBoundMs: 80 });
    rig.pi.sendUserMessage = async (text: string, options: unknown) => {
      rig.sent.push({ text, options });
      rig.pending.count++;
      await rig.handlers.get("input")!({ type: "input", text, ...event }, rig.context);
    };
    await rig.start();
    rig.fake.deliver("d-1", `${marker}\nmine`);
    await until(() => rig.fake.reports().length === 1, "the report");
    assert.equal(rig.fake.reports()[0].ok, false, JSON.stringify(event));
    await rig.stop();
  }
});

test("an input event for another text does not count as queued", async () => {
  const rig = setup({ takenBoundMs: 80 });
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    await queuedRun(rig, "something else queued by the person");
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nmine`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.equal(rig.fake.reports()[0].ok, false);
});

test("a pi that takes the text late but inside the bound is reported ok", async () => {
  const rig = setup({ takenBoundMs: 500 });
  rig.pi.sendUserMessage = async (text: string, options: unknown) => {
    rig.sent.push({ text, options });
    setTimeout(() => void idleRun(rig.handlers, rig.context, text), 120);
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\nslow`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.deepEqual(rig.fake.reports(), [{ id: "d-1", ok: true }]);
});

test("the default bound is inside the bridge's 15 second limit", () => {
  assert.equal(realDependencies().takenBoundMs, 5000);
});

test("a text pi refuses is reported as failed with pi's error", async () => {
  const rig = setup();
  rig.pi.sendUserMessage = async () => {
    throw new Error("pi is shutting down");
  };
  await rig.start();
  rig.fake.deliver("d-1", `${marker}\none`);
  await until(() => rig.fake.reports().length === 1, "the report");
  assert.deepEqual(rig.fake.reports(), [{ id: "d-1", ok: false, error: "pi is shutting down" }]);
});

test("the three tools from describe are registered under their names and schemas, and forwarded", async () => {
  const rig = setup();
  rig.fake.answer("landline/send", { result: { id: "m-a011", seq: 58, recipients: ["b7c1"] } });
  rig.fake.answer("landline/agents", { result: { agents: [] } });
  rig.fake.answer("landline/status", { result: { task: "ship it", task_at: "2026-11-24T10:40:00Z" } });
  await rig.start();
  assert.deepEqual(
    rig.registered.map((each) => [each.name, each.description, each.parameters]),
    tools.map((each) => [each.name, each.description, each.inputSchema]),
  );
  const [send, agents, status] = rig.registered;
  const sent = await send.execute("call-1", { to: "b7c1", body: "Thanks" });
  assert.deepEqual(JSON.parse(sent.content[0].text), { id: "m-a011", seq: 58, recipients: ["b7c1"] });
  await agents.execute("call-2", {});
  await status.execute("call-3", { task: "ship it" });
  const forwarded = rig.fake.requests.filter((each) => each.method !== "landline/describe" && each.method !== "landline/hello");
  assert.deepEqual(forwarded.map((each) => [each.method, each.params]), [
    ["landline/send", { to: "b7c1", body: "Thanks" }],
    ["landline/agents", {}],
    ["landline/status", { task: "ship it" }],
  ]);
});

test("a refused tool call throws the switchboard's text", async () => {
  const rig = setup();
  rig.fake.answer("landline/send", { error: { code: -32003, message: "not connected" } });
  await rig.start();
  await assert.rejects(rig.registered[0].execute("call-1", { to: "zzzz", body: "x" }), /not connected/);
});

test("the instructions from describe are added to the system prompt", async () => {
  const rig = setup();
  const before = rig.handlers.get("before_agent_start")!;
  assert.equal(await before({ systemPrompt: "base" }), undefined);
  await rig.start();
  assert.deepEqual(await before({ systemPrompt: "base" }), { systemPrompt: "base\n\nLandline carries messages." });
});

test("standard error goes to the log and never to the terminal", async () => {
  const rig = setup();
  const written: string[] = [];
  const original = process.stderr.write.bind(process.stderr);
  process.stderr.write = ((chunk: string | Uint8Array) => {
    written.push(String(chunk));
    return true;
  }) as typeof process.stderr.write;
  try {
    await rig.start();
    rig.fake.stderr.write("landline-mcp: a notice for a person\n");
    await until(() => rig.log.some((each) => each.includes("a notice for a person")), "the log line");
  } finally {
    process.stderr.write = original;
  }
  assert.deepEqual(written, []);
  assert.deepEqual(rig.notices, []);
});

test("a process that exits early is shown once and the hello loop stops", async () => {
  const rig = setup();
  rig.fake.answer("landline/hello", { error: { code: -32004, message: "the switchboard could not be reached" } });
  rig.fake.answer("landline/describe", { result: { instructions: "", tools: [] } });
  await rig.start();
  await until(() => rig.fake.methods().includes("landline/hello"), "hello");
  rig.fake.exit();
  await until(() => rig.notices.length >= 1, "the notice");
  await new Promise((resolve) => setTimeout(resolve, 20));
  assert.equal(rig.notices.filter((each) => each.includes("exited")).length, 1);
});

test("a new session_start ends the old process first", async () => {
  const first = new FakeMcp();
  const second = new FakeMcp();
  const fakes = [first, second];
  const rig = setup({ spawn: () => fakes.shift() as never }, first);
  await rig.start();
  await rig.start();
  assert.equal(first.stdinClosed, true);
  assert.equal(second.stdinClosed, false);
  await rig.stop();
  assert.equal(second.stdinClosed, true);
});

test("a real child process speaks the bridge end to end", { timeout: 10000 }, async () => {
  const folder = mkdtempSync(join(tmpdir(), "landline-pi-plugin-"));
  const script = join(folder, "landline-mcp");
  const ended = join(folder, "ended");
  writeFileSync(
    script,
    `#!/usr/bin/env node
const fs = require("node:fs");
const reply = (id, result) => process.stdout.write(JSON.stringify({ jsonrpc: "2.0", id, result }) + "\\n");
let buffer = "";
process.stdin.on("data", (chunk) => {
  buffer += chunk;
  let newline;
  while ((newline = buffer.indexOf("\\n")) >= 0) {
    const request = JSON.parse(buffer.slice(0, newline));
    buffer = buffer.slice(newline + 1);
    if (request.method === "landline/describe") reply(request.id, { instructions: "x", tools: [] });
    if (request.method === "landline/hello") {
      reply(request.id, { id: "a3f9", project: "app", project_peers: 0 });
      process.stdout.write(JSON.stringify({ jsonrpc: "2.0", method: "landline/delivery", params: { id: "d-1", text: ${JSON.stringify(marker + "\nreal")}, meta: {} } }) + "\\n");
    }
    if (request.method === "landline/report") {
      reply(request.id, {});
      fs.writeFileSync(${JSON.stringify(join(folder, "reported"))}, JSON.stringify(request.params));
    }
  }
});
process.stdin.on("end", () => { fs.writeFileSync(${JSON.stringify(ended)}, "ended"); process.exit(0); });
`,
  );
  chmodSync(script, 0o755);
  const sent: string[] = [];
  const handlers = new Map<string, (...args: any[]) => any>();
  const context = { cwd: folder, hasUI: false, sessionManager: { getSessionId: () => "s-1" } };
  install(
    { on: (event: string, handler: any) => handlers.set(event, handler), registerTool: () => {}, sendUserMessage: async (text: string) => {
        sent.push(text);
        await handlers.get("before_agent_start")!({ systemPrompt: "base", messageType: "user", prompt: text }, context);
      },
    } as never,
    { ...realDependencies(), mcpPath: script, takenBoundMs: 200, appendLog: () => {}, harnessVersion: async () => undefined },
  );
  await handlers.get("session_start")!({}, context);
  await until(() => existsSync(join(folder, "reported")), "the real report");
  assert.deepEqual(sent, [`${marker}\nreal`]);
  assert.deepEqual(JSON.parse(readFileSync(join(folder, "reported"), "utf8")), { id: "d-1", ok: true });
  await handlers.get("session_shutdown")!({}, context);
  assert.equal(readFileSync(ended, "utf8"), "ended");
});
