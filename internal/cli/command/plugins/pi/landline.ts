// managed by landline setup, build dev
import { spawn as nodeSpawn } from "node:child_process";
import { appendFileSync, mkdirSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

const landlineMcpPath = "landline-mcp";
const bridgeVersion = 1;
const unreachableCode = -32004;
const processGoneCode = 0;
const firstRetryDelayMs = 1000;
const longestRetryDelayMs = 30000;
const stopGraceMs = 5000;
const takenBoundMs = 5000;
const takenPollMs = 20;
const notTakenError = "pi did not take the text; check its model and login";
const removedVariables = [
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

type Json = Record<string, unknown>;
type Pending = { resolve: (value: Json) => void; reject: (error: Error) => void };
type Child = {
  stdin: { write(text: string): unknown; end(): unknown; on?(event: "error", listener: (error: Error) => void): unknown };
  stdout: { on(event: "data", listener: (chunk: Buffer | string) => void): unknown };
  stderr: { on(event: "data", listener: (chunk: Buffer | string) => void): unknown };
  on(event: "exit" | "error", listener: (...args: any[]) => void): unknown;
  kill(signal?: string): unknown;
};
type Context = {
  cwd: string;
  hasUI?: boolean;
  model?: { id?: string };
  sessionManager: { getSessionId(): string };
  ui?: { notify(message: string, type?: "info" | "warning" | "error"): void };
  hasPendingMessages?(): boolean;
};
type Watch = { text: string; started: boolean; queuedIn?: Context };
export type Dependencies = {
  mcpPath: string;
  env: Record<string, string | undefined>;
  spawn: (path: string, args: string[], options: { env: Record<string, string | undefined>; stdio: string[] }) => Child;
  appendLog: (text: string) => void;
  wait: (milliseconds: number, signal: AbortSignal) => Promise<void>;
  harnessVersion: () => Promise<string | undefined>;
  takenBoundMs: number;
};

class BridgeError extends Error {
  code: number;
  constructor(code: number, message: string) {
    super(message);
    this.code = code;
  }
}

export function agentDirectory(env: Record<string, string | undefined>): string {
  return env.PI_CODING_AGENT_DIR || join(homedir(), ".pi", "agent");
}

export function realDependencies(): Dependencies {
  const logPath = join(agentDirectory(process.env), "landline-mcp.log");
  return {
    mcpPath: landlineMcpPath,
    takenBoundMs,
    env: process.env,
    spawn: (path, args, options) => nodeSpawn(path, args, options as never) as unknown as Child,
    appendLog: (text) => {
      try {
        mkdirSync(dirname(logPath), { recursive: true });
        appendFileSync(logPath, text);
      } catch {}
    },
    wait: (milliseconds, signal) =>
      new Promise((resolve) => {
        const timer = setTimeout(resolve, milliseconds);
        signal.addEventListener("abort", () => {
          clearTimeout(timer);
          resolve();
        });
      }),
    harnessVersion: async () => {
      try {
        const pi = await import("@earendil-works/pi-coding-agent");
        return pi.VERSION;
      } catch {
        return undefined;
      }
    },
  };
}

export function install(pi: ExtensionAPI, dependencies: Dependencies): void {
  const api = pi as any;
  let running: Running | undefined;
  let instructions = "";
  const watches = new Set<Watch>();

  async function tookText(watch: Watch): Promise<boolean> {
    const deadline = Date.now() + dependencies.takenBoundMs;
    for (;;) {
      if (watch.started || watch.queuedIn?.hasPendingMessages?.()) return true;
      if (Date.now() >= deadline) return false;
      await new Promise((resolve) => setTimeout(resolve, takenPollMs));
    }
  }

  class Running {
    child: Child;
    stopped = false;
    gone = false;
    stop = new AbortController();
    pending = new Map<number, Pending>();
    nextId = 1;
    buffer = "";
    exited: Promise<void>;
    context: Context;

    constructor(context: Context) {
      this.context = context;
      const env = { ...dependencies.env };
      for (const name of removedVariables) delete env[name];
      this.child = dependencies.spawn(dependencies.mcpPath, [], { env, stdio: ["pipe", "pipe", "pipe"] });
      this.exited = new Promise((resolve) => {
        this.child.on("exit", () => {
          this.gone = true;
          this.failPending("landline-mcp exited");
          if (!this.stopped) this.show("landline-mcp exited, so this session no longer reaches Landline", "error");
          resolve();
        });
        this.child.on("error", (error: Error) => {
          this.gone = true;
          this.log(`landline-mcp could not start: ${error.message}\n`);
          this.show(`landline-mcp could not start: ${error.message}`, "error");
          this.failPending(error.message);
          resolve();
        });
      });
      this.child.stdin.on?.("error", (error) => this.log(`landline-mcp standard input failed: ${error.message}\n`));
      this.child.stdout.on("data", (chunk) => this.read(String(chunk)));
      this.child.stderr.on("data", (chunk) => this.log(String(chunk)));
    }

    log(text: string) {
      dependencies.appendLog(text);
    }

    show(message: string, level: "info" | "warning" | "error") {
      if (this.context.hasUI !== false) this.context.ui?.notify(message, level);
    }

    failPending(message: string) {
      for (const each of this.pending.values()) each.reject(new BridgeError(processGoneCode, message));
      this.pending.clear();
    }

    read(text: string) {
      this.buffer += text;
      let newline: number;
      while ((newline = this.buffer.indexOf("\n")) >= 0) {
        const line = this.buffer.slice(0, newline);
        this.buffer = this.buffer.slice(newline + 1);
        if (line.trim() !== "") this.handle(line);
      }
    }

    handle(line: string) {
      let message: any;
      try {
        message = JSON.parse(line);
      } catch {
        this.log(`landline-mcp wrote a line that is not JSON: ${line}\n`);
        return;
      }
      if (message.id !== undefined && message.method === undefined) {
        const waiting = this.pending.get(message.id);
        this.pending.delete(message.id);
        if (!waiting) return;
        if (message.error) waiting.reject(new BridgeError(message.error.code, message.error.message));
        else waiting.resolve(message.result ?? {});
        return;
      }
      if (message.method === "landline/delivery") void this.deliver(message.params);
    }

    request(method: string, params?: Json): Promise<Json> {
      if (this.stopped) return Promise.reject(new BridgeError(processGoneCode, "the session ended"));
      if (this.gone) return Promise.reject(new BridgeError(processGoneCode, "landline-mcp exited"));
      const id = this.nextId++;
      const line = JSON.stringify(params === undefined ? { jsonrpc: "2.0", id, method } : { jsonrpc: "2.0", id, method, params });
      return new Promise((resolve, reject) => {
        this.pending.set(id, { resolve, reject });
        this.child.stdin.write(line + "\n");
      });
    }

    async deliver(delivery: { id: string; text: string }) {
      let report: Json;
      if (this.stopped) report = { id: delivery.id, ok: false, error: "the session ended" };
      else {
        const watch: Watch = { text: delivery.text, started: false };
        watches.add(watch);
        try {
          await api.sendUserMessage(delivery.text, { deliverAs: "followUp" });
          report = (await tookText(watch)) ? { id: delivery.id, ok: true } : { id: delivery.id, ok: false, error: notTakenError };
        } catch (error) {
          report = { id: delivery.id, ok: false, error: error instanceof Error ? error.message : String(error) };
        } finally {
          watches.delete(watch);
        }
      }
      try {
        await this.request("landline/report", report);
      } catch (error) {
        this.log(`the report for delivery ${delivery.id} failed: ${(error as Error).message}\n`);
      }
    }

    async hello(claims: Json) {
      let delay = firstRetryDelayMs;
      while (!this.stopped) {
        try {
          await this.request("landline/hello", claims);
          return;
        } catch (error) {
          const failure = error as BridgeError;
          if (this.gone) return;
          if (failure.code !== unreachableCode || this.stopped) {
            this.log(`landline/hello failed: ${failure.message}\n`);
            this.show(`Landline: ${failure.message}`, "error");
            return;
          }
          this.log(`landline/hello waits ${delay}ms: ${failure.message}\n`);
          await dependencies.wait(delay, this.stop.signal);
          delay = Math.min(delay * 2, longestRetryDelayMs);
        }
      }
    }

    async end() {
      if (this.stopped) return this.exited;
      this.stopped = true;
      this.stop.abort();
      this.child.stdin.end();
      const forced = setTimeout(() => this.child.kill("SIGKILL"), stopGraceMs);
      forced.unref?.();
      await this.exited;
      clearTimeout(forced);
    }
  }

  function registerTools(session: Running, tools: Json[]) {
    for (const tool of tools) {
      const name = String(tool.name);
      const method = `landline/${name.replace(/^landline_/, "")}`;
      api.registerTool({
        name,
        label: name,
        description: String(tool.description),
        parameters: tool.inputSchema,
        async execute(_id: string, params: Json) {
          const result = await session.request(method, params);
          return { content: [{ type: "text", text: JSON.stringify(result) }], details: result };
        },
      });
    }
  }

  pi.on("session_start", async (_event: unknown, ctx: Context) => {
    if (running) await running.end();
    const session = new Running(ctx);
    running = session;
    try {
      const described = await session.request("landline/describe");
      instructions = String(described.instructions ?? "");
      registerTools(session, (described.tools as Json[]) ?? []);
    } catch (error) {
      session.log(`landline/describe failed: ${(error as Error).message}\n`);
      session.show(`Landline: ${(error as Error).message}`, "error");
      return;
    }
    const claims: Json = { bridge: bridgeVersion, harness: "pi", session: ctx.sessionManager.getSessionId(), folder: ctx.cwd };
    const version = await dependencies.harnessVersion();
    if (version) claims.harness_version = version;
    if (ctx.model?.id) claims.model = ctx.model.id;
    const effort = api.getThinkingLevel?.();
    if (effort) claims.effort = effort;
    void session.hello(claims);
  });

  pi.on("input", async (event: { text: string; source: string; streamingBehavior?: string }, ctx: Context) => {
    if (event.source !== "extension" || event.streamingBehavior !== "followUp") return undefined;
    for (const watch of watches) if (watch.text === event.text) watch.queuedIn = ctx;
    return undefined;
  });

  pi.on("before_agent_start", async (event: { systemPrompt: string; messageType?: string; prompt?: string }) => {
    if (event.messageType === "user") for (const watch of watches) if (watch.text === event.prompt) watch.started = true;
    if (!instructions) return undefined;
    return { systemPrompt: `${event.systemPrompt}\n\n${instructions}` };
  });

  pi.on("session_shutdown", async () => {
    const session = running;
    running = undefined;
    await session?.end();
  });
}

export default function (pi: ExtensionAPI): void {
  install(pi, realDependencies());
}
