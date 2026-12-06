import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import type { LoadedInstallation, RuntimeAction } from "../resource-loader";
import type {
  DesktopPetPlayerPort,
  PlayerLifecyclePort,
  PlayerState,
  PlayerSubmissionIdentity,
  PlayerSwitchContext,
} from "../player-port";
import {
  ActionPriorities,
  DesktopPetActionScheduler,
  EventSources,
  type DesktopPetActionRequest,
  type SchedulerEvent,
} from "../action-scheduler";
import {
  makeLoadedInstallation,
  makeRuntimeAction,
  installManualRaf,
  type ManualRafController,
} from "./helpers";



class SchedulerTestPlayer implements DesktopPetPlayerPort, PlayerLifecyclePort {
  private loaded: LoadedInstallation | null = null;
  private currentAction: RuntimeAction | null = null;
  private state: PlayerState = "idle";
  private loopCount = 0;
  private sustainedActionMap = new Map<string, string>();

  attachLoaded(loaded: LoadedInstallation): void {
    this.loaded = loaded;
    this.currentAction = null;
    this.state = "idle";
    this.loopCount = 0;
  }

  detachLoaded(): void {
    this.loaded = null;
    this.currentAction = null;
    this.state = "stopped";
    this.loopCount = 0;
  }

  setSustainedActionMap(map: Record<string, string>): void {
    this.sustainedActionMap = new Map(Object.entries(map));
  }

  play(action: RuntimeAction): void {
    this.currentAction = action;
    this.state = "playing";
    this.loopCount = 0;
  }

  switchAction(action: RuntimeAction, context?: PlayerSwitchContext): PlayerSubmissionIdentity {
    this.play(action);
    return { commandId: context?.commandId ?? `test-command-${action.key}` };
  }

  pause(): void {
    if (this.state === "playing") this.state = "paused";
  }

  resume(): void {
    if (this.state === "paused") this.state = "playing";
  }

  stop(): void {
    this.currentAction = null;
    this.state = "stopped";
    this.loopCount = 0;
  }

  getCurrentAction(): RuntimeAction | null {
    return this.currentAction;
  }

  getState(): PlayerState {
    return this.state;
  }

  getLoopCount(): number {
    return this.loopCount;
  }

  getFallbackChain(action: RuntimeAction, loaded?: LoadedInstallation | null): RuntimeAction[] {
    const source = loaded ?? this.loaded;
    if (!source) return [];
    const result: RuntimeAction[] = [];
    const seen = new Set<string>();
    const push = (candidate: RuntimeAction | undefined | null) => {
      if (!candidate || !candidate.available || seen.has(candidate.key) || candidate.key === action.key) return;
      seen.add(candidate.key);
      result.push(candidate);
    };
    if (action.returnAction) push(source.actions.get(action.returnAction));
    const sustained = this.sustainedActionMap.get(action.key);
    if (sustained) push(source.actions.get(sustained));
    push(source.defaultAction);
    for (const candidate of source.actions.values()) push(candidate);
    return result;
  }
}

class IdentitySchedulerTestPlayer extends SchedulerTestPlayer {
  private sequence = 0;
  lastContext: PlayerSwitchContext | undefined;

  override switchAction(
    action: RuntimeAction,
    context?: PlayerSwitchContext,
  ): PlayerSubmissionIdentity {
    this.lastContext = context;
    super.switchAction(action);
    this.sequence += 1;
    return {
      commandId: context?.commandId ?? `test-command-${this.sequence}`,
    };
  }
}

interface SchedulerSpy {
  events: Array<{
    event: SchedulerEvent;
    request: DesktopPetActionRequest;
    actionKey: string | null;
  }>;
}

function makeSpy(): SchedulerSpy {
  const events: SchedulerSpy["events"] = [];
  return { events };
}

function makeRequest(
  overrides: Partial<DesktopPetActionRequest>,
): DesktopPetActionRequest {
  const base: DesktopPetActionRequest = {
    actionKey: "idle",
    source: EventSources.MANUAL,
    priority: ActionPriorities.DEFAULT_IDLE,
    interrupt: false,
  };
  return { ...base, ...overrides };
}

describe("DesktopPetActionScheduler", () => {
  let player: SchedulerTestPlayer;
  let raf: ManualRafController;
  let spy: SchedulerSpy;
  let scheduler: DesktopPetActionScheduler;

  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(1_800_000_000_000);
    const manualRaf = installManualRaf();
    raf = {
      nextTick: (deltaMs) => {
        manualRaf.nextTick(deltaMs);
        vi.setSystemTime(Date.now() + deltaMs);
      },
      advance: (totalMs, intervalMs) => {
        manualRaf.advance(totalMs, intervalMs);
        vi.setSystemTime(Date.now() + totalMs);
      },
      getTime: manualRaf.getTime,
      restore: manualRaf.restore,
    };
    player = new SchedulerTestPlayer();
    spy = makeSpy();
    scheduler = new DesktopPetActionScheduler(player, {
      onEvent: (event, request, action) => {
        spy.events.push({
          event,
          request,
          actionKey: action ? action.key : null,
        });
      },
    });
  });

  afterEach(() => {
    scheduler.dispose();
    player.stop();
    raf.restore();
    vi.useRealTimers();
  });

  function attachAndAdvance(): ReturnType<typeof makeLoadedInstallation> {
    const loaded = makeLoadedInstallation();
    scheduler.attachLoaded(loaded);
    raf.nextTick(500);
    return loaded;
  }

  it("attachLoaded 后自动播放默认待机动作", () => {
    const loaded = makeLoadedInstallation();
    scheduler.attachLoaded(loaded);

    expect(player.getCurrentAction()?.key).toBe("idle");
    expect(scheduler.getCurrent()?.actionKey).toBe("idle");
  });

  it("高优先级拖动可打断低优先级默认待机", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    const result = scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    expect(result).toBe("played");
    expect(player.getCurrentAction()?.key).toBe("dragged");
  });

  it("显式 0ms timing 合同不会被默认 300ms 下限覆盖", () => {
    const loaded = attachAndAdvance();
    const current = makeRuntimeAction({
      key: "contract_current",
      loopType: "loop",
      interruptible: true,
      minimumPlayMs: 0,
      interruptAfterMs: 0,
    });
    const next = makeRuntimeAction({
      key: "contract_next",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set(current.key, current);
    loaded.actions.set(next.key, next);

    expect(scheduler.submit(
      makeRequest({
        actionKey: current.key,
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: true,
        metadata: { minimumPlayMs: "0", interruptAfterMs: "0" },
      }),
    )).toBe("played");
    expect(scheduler.submit(
      makeRequest({
        actionKey: next.key,
        source: EventSources.MANUAL,
        priority: ActionPriorities.THINKING,
        interrupt: true,
      }),
    )).toBe("played");
    expect(player.getCurrentAction()?.key).toBe(next.key);
  });

  it("显式 returnTo=default 会覆盖包自身返回策略", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const localScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();
    const action = makeRuntimeAction({
      key: "runtime_return_default",
      returnTo: { type: "previous" },
    });
    loaded.actions.set(action.key, action);
    localScheduler.attachLoaded(loaded);
    raf.nextTick(500);

    expect(localScheduler.submit(
      makeRequest({
        actionKey: action.key,
        source: EventSources.MANUAL,
        priority: ActionPriorities.THINKING,
        interrupt: true,
        metadata: { returnTo: "default" },
      }),
    )).toBe("played");
    expect(identityPlayer.lastContext?.returnOverride).toEqual({ type: "default" });

    localScheduler.dispose();
  });

  it("完全缺省 timing 时保留 300ms 安全下限", () => {
    const loaded = attachAndAdvance();
    const current = makeRuntimeAction({
      key: "default_timing_current",
      loopType: "loop",
      interruptible: true,
    });
    const next = makeRuntimeAction({
      key: "default_timing_next",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set(current.key, current);
    loaded.actions.set(next.key, next);

    expect(scheduler.submit(
      makeRequest({
        actionKey: current.key,
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: true,
      }),
    )).toBe("played");
    scheduler.notifyActionStarted(
      current.key,
      "pb-default-timing",
      `test-command-${current.key}`,
    );

    expect(scheduler.submit(
      makeRequest({
        actionKey: next.key,
        source: EventSources.MANUAL,
        priority: ActionPriorities.THINKING,
        interrupt: true,
      }),
    )).toBe("queued");
    expect(player.getCurrentAction()?.key).toBe(current.key);
  });

  it("低优先级不得打断高优先级", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    const result = scheduler.submit(
      makeRequest({
        actionKey: "idle",
        source: EventSources.IDLE,
        priority: ActionPriorities.DEFAULT_IDLE,
        interrupt: true,
      }),
    );

    expect(result).not.toBe("played");
    expect(player.getCurrentAction()?.key).toBe("dragged");
  });

  it("队列上限 5，超过时丢弃低优先级旧动作", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);
    const extraActions = ["a1", "a2", "a3", "a4", "a5", "a6"];
    for (const key of extraActions) {
      loaded.actions.set(
        key,
        makeRuntimeAction({ key, loopType: "loop", interruptible: true }),
      );
    }

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    for (let i = 0; i < 6; i++) {
      scheduler.submit(
        makeRequest({
          actionKey: `a${i + 1}`,
          source: EventSources.MANUAL,
          priority: ActionPriorities.EMOTION + i,
          interrupt: false,
          dedupeKey: `a${i + 1}`,
        }),
      );
    }

    expect(scheduler.getQueue().length).toBeLessThanOrEqual(5);
  });

  it("不累积待机动作（队列非空时低优先级 idle 不入队）", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );
    scheduler.notifyActionStarted(
      "dragged",
      "pb-dragged",
      "test-command-dragged",
    );

    scheduler.submit(
      makeRequest({
        actionKey: "happy",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: false,
        dedupeKey: "happy-1",
      }),
    );

    const result = scheduler.submit(
      makeRequest({
        actionKey: "idle",
        source: EventSources.IDLE,
        priority: ActionPriorities.DEFAULT_IDLE,
        interrupt: false,
      }),
    );

    expect(result).toBe("rejected");
    expect(scheduler.getQueue().length).toBe(1);
  });

  it("合并相同来源相同动作请求（相同 dedupeKey+actionKey 替换）", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    scheduler.submit(
      makeRequest({
        actionKey: "happy",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: false,
        dedupeKey: "emotion-1",
      }),
    );

    scheduler.submit(
      makeRequest({
        actionKey: "happy",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION + 1,
        interrupt: false,
        dedupeKey: "emotion-1",
      }),
    );

    expect(scheduler.getQueue().length).toBe(1);
    expect(scheduler.getQueue()[0].priority).toBe(ActionPriorities.EMOTION + 1);
  });

  it("speaking 状态期间只触发一次 chat_speaking", () => {
    const loaded = attachAndAdvance();
    const speaking = makeRuntimeAction({
      key: "speaking",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("speaking", speaking);

    scheduler.setSustainedState("speaking");

    const r1 = scheduler.submit(
      makeRequest({
        actionKey: "speaking",
        source: EventSources.CHAT_SPEAKING,
        priority: ActionPriorities.SPEAKING,
        interrupt: true,
        dedupeKey: "chat_speaking",
      }),
    );
    expect(r1).toBe("played");

    const r2 = scheduler.submit(
      makeRequest({
        actionKey: "speaking",
        source: EventSources.CHAT_SPEAKING,
        priority: ActionPriorities.SPEAKING,
        interrupt: true,
        dedupeKey: "chat_speaking",
      }),
    );
    expect(r2).toBe("rejected");
  });

  it("thinking 同轮对话只触发一次（相同 dedupeKey 合并）", () => {
    const loaded = attachAndAdvance();
    const thinking = makeRuntimeAction({
      key: "thinking",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("thinking", thinking);
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    scheduler.submit(
      makeRequest({
        actionKey: "thinking",
        source: EventSources.CHAT_THINKING,
        priority: ActionPriorities.THINKING,
        interrupt: false,
        dedupeKey: "turn-1-thinking",
      }),
    );

    scheduler.submit(
      makeRequest({
        actionKey: "thinking",
        source: EventSources.CHAT_THINKING,
        priority: ActionPriorities.THINKING,
        interrupt: false,
        dedupeKey: "turn-1-thinking",
      }),
    );

    expect(scheduler.getQueue().length).toBe(1);
  });

  it("hovered 2-5 秒冷却内被拒绝，冷却后可再次触发", () => {
    const loaded = attachAndAdvance();
    const hovered = makeRuntimeAction({
      key: "hovered",
      loopType: "once",
      frameCount: 2,
      frameDurationMs: 100,
      interruptible: true,
    });
    loaded.actions.set("hovered", hovered);

    const r1 = scheduler.submit(
      makeRequest({
        actionKey: "hovered",
        source: EventSources.USER_HOVER,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    expect(r1).toBe("played");
    scheduler.notifyActionStarted(
      "hovered",
      "pb-hovered",
      "test-command-hovered",
    );

    const r2 = scheduler.submit(
      makeRequest({
        actionKey: "hovered",
        source: EventSources.USER_HOVER,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    expect(r2).toBe("rejected");

    raf.nextTick(200);
    raf.nextTick(3500);
    scheduler.notifyActionCompleted(
      "hovered",
      "pb-hovered",
      "test-command-hovered",
    );

    const r3 = scheduler.submit(
      makeRequest({
        actionKey: "hovered",
        source: EventSources.USER_HOVER,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    expect(r3).toBe("played");
  });

  it("clicked 短冷却内被拒绝", () => {
    const loaded = attachAndAdvance();
    const clicked = makeRuntimeAction({
      key: "clicked",
      loopType: "once",
      frameCount: 2,
      frameDurationMs: 100,
      interruptible: true,
    });
    loaded.actions.set("clicked", clicked);

    const r1 = scheduler.submit(
      makeRequest({
        actionKey: "clicked",
        source: EventSources.USER_CLICK,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    expect(r1).toBe("played");

    const r2 = scheduler.submit(
      makeRequest({
        actionKey: "clicked",
        source: EventSources.USER_CLICK,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    expect(r2).toBe("rejected");
  });

  it("clicked 冷却结束后可再次触发", () => {
    const loaded = attachAndAdvance();
    const clicked = makeRuntimeAction({
      key: "clicked",
      loopType: "once",
      frameCount: 2,
      frameDurationMs: 100,
      interruptible: true,
    });
    loaded.actions.set("clicked", clicked);

    scheduler.submit(
      makeRequest({
        actionKey: "clicked",
        source: EventSources.USER_CLICK,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    scheduler.notifyActionStarted(
      "clicked",
      "pb-clicked-cooldown",
      "test-command-clicked",
    );

    raf.nextTick(200);
    raf.nextTick(600);
    scheduler.notifyActionCompleted(
      "clicked",
      "pb-clicked-cooldown",
      "test-command-clicked",
    );

    const r3 = scheduler.submit(
      makeRequest({
        actionKey: "clicked",
        source: EventSources.USER_CLICK,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );
    expect(r3).toBe("played");
  });

  it("回退映射：double_clicked 不存在时回退到 clicked → happy → idle", () => {
    const loaded = attachAndAdvance();
    const clicked = makeRuntimeAction({
      key: "clicked",
      loopType: "once",
      interruptible: true,
    });
    loaded.actions.set("clicked", clicked);

    const result = scheduler.submit(
      makeRequest({
        actionKey: "double_clicked",
        source: EventSources.USER_DOUBLE_CLICK,
        priority: ActionPriorities.CLICK,
        interrupt: true,
      }),
    );

    expect(result).toBe("fallback");
    const fallbackEvents = spy.events.filter(
      (e) => e.event === "action-fallback",
    );
    expect(fallbackEvents.length).toBeGreaterThan(0);
    expect(fallbackEvents[0].actionKey).toBe("clicked");
  });

  it("回退映射：speaking 不存在时回退到 listening → idle", () => {
    const loaded = attachAndAdvance();
    const listening = makeRuntimeAction({
      key: "listening",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("listening", listening);

    const result = scheduler.submit(
      makeRequest({
        actionKey: "speaking",
        source: EventSources.CHAT_SPEAKING,
        priority: ActionPriorities.SPEAKING,
        interrupt: true,
      }),
    );

    expect(result).toBe("fallback");
    expect(player.getCurrentAction()?.key).toBe("listening");
  });

  it("回退映射：thinking 不存在时回退到 waiting → idle", () => {
    const loaded = attachAndAdvance();
    const waiting = makeRuntimeAction({
      key: "waiting",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("waiting", waiting);

    const result = scheduler.submit(
      makeRequest({
        actionKey: "thinking",
        source: EventSources.CHAT_THINKING,
        priority: ActionPriorities.THINKING,
        interrupt: true,
      }),
    );

    expect(result).toBe("fallback");
    expect(player.getCurrentAction()?.key).toBe("waiting");
  });

  it("回退映射：dragged 不存在时回退到 picked_up → idle", () => {
    const loaded = attachAndAdvance();
    const pickedUp = makeRuntimeAction({
      key: "picked_up",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("picked_up", pickedUp);

    const result = scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    expect(result).toBe("fallback");
    expect(player.getCurrentAction()?.key).toBe("picked_up");
  });

  it("回退映射：land 不存在时回退到 idle", () => {
    const loaded = attachAndAdvance();

    const result = scheduler.submit(
      makeRequest({
        actionKey: "land",
        source: EventSources.SYSTEM,
        priority: ActionPriorities.FALL,
        interrupt: true,
      }),
    );

    expect(result).toBe("fallback");
    expect(player.getCurrentAction()?.key).toBe("idle");
  });

  it("forceInterrupt user_drag 中断当前并播放回退动作", () => {
    const loaded = attachAndAdvance();
    const pickedUp = makeRuntimeAction({
      key: "picked_up",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("picked_up", pickedUp);

    scheduler.forceInterrupt("user_drag");

    expect(player.getCurrentAction()?.key).toBe("picked_up");
  });

  it("forceInterrupt app_exit 中断当前且不播放回退动作", () => {
    attachAndAdvance();

    scheduler.forceInterrupt("app_exit");

    expect(scheduler.getCurrent()).toBeNull();
    expect(player.getState()).toBe("stopped");
  });

  it("forceInterrupt resource_invalid 中断当前并恢复默认待机", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    scheduler.forceInterrupt("resource_invalid");

    expect(scheduler.getCurrent()).not.toBeNull();
    expect(player.getCurrentAction()?.key).toBe("idle");
  });

  it("setSustainedState 切换时清除 speaking 冷却记录", () => {
    const loaded = attachAndAdvance();
    const speaking = makeRuntimeAction({
      key: "speaking",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("speaking", speaking);

    scheduler.setSustainedState("speaking");
    scheduler.submit(
      makeRequest({
        actionKey: "speaking",
        source: EventSources.CHAT_SPEAKING,
        priority: ActionPriorities.SPEAKING,
        interrupt: true,
        dedupeKey: "chat_speaking",
      }),
    );

    scheduler.forceInterrupt("app_exit");
    scheduler.setSustainedState("idle");
    scheduler.setSustainedState("speaking");
    scheduler.attachLoaded(loaded);
    raf.nextTick(500);

    const r = scheduler.submit(
      makeRequest({
        actionKey: "speaking",
        source: EventSources.CHAT_SPEAKING,
        priority: ActionPriorities.SPEAKING,
        interrupt: true,
        dedupeKey: "chat_speaking",
      }),
    );
    expect(r).toBe("played");
  });

  it("clearQueue 清空等待队列", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "loop",
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );

    scheduler.submit(
      makeRequest({
        actionKey: "happy",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: false,
        dedupeKey: "happy-1",
      }),
    );

    scheduler.clearQueue();
    expect(scheduler.getQueue().length).toBe(0);
  });

  it("detachLoaded 后 submit 返回 rejected", () => {
    const loaded = makeLoadedInstallation();
    scheduler.attachLoaded(loaded);
    scheduler.detachLoaded();

    const result = scheduler.submit(
      makeRequest({
        actionKey: "idle",
        source: EventSources.MANUAL,
        priority: ActionPriorities.DEFAULT_IDLE,
        interrupt: false,
      }),
    );

    expect(result).toBe("rejected");
  });

  it("expiresAt 已过期请求被拒绝", () => {
    const loaded = attachAndAdvance();

    const pastTime = Date.now() - 1_000;
    const result = scheduler.submit(
      makeRequest({
        actionKey: "happy",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: true,
        expiresAt: pastTime,
      }),
    );

    expect(result).toBe("rejected");
  });

  it("idle 同一动作连续实际播放次数受限", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const localScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();
    loaded.actions.set(
      "idle_variant",
      makeRuntimeAction({ key: "idle_variant", loopType: "once", interruptible: true }),
    );
    localScheduler.attachLoaded(loaded);

    for (let i = 1; i <= 2; i++) {
      const commandId = `idle-repeat-${i}`;
      expect(localScheduler.submit(makeRequest({
        actionKey: "idle_variant",
        source: EventSources.IDLE,
        priority: ActionPriorities.RANDOM_IDLE,
        interrupt: true,
        dedupeKey: "idle-repeat",
        metadata: { runtimeCommandId: commandId },
      }))).toBe("played");
      localScheduler.notifyActionStarted("idle_variant", `pb-repeat-${i}`, commandId);
      localScheduler.notifyActionCompleted("idle_variant", `pb-repeat-${i}`, commandId);
    }

    expect(localScheduler.submit(makeRequest({
      actionKey: "idle_variant",
      source: EventSources.IDLE,
      priority: ActionPriorities.RANDOM_IDLE,
      interrupt: true,
      dedupeKey: "idle-repeat",
      metadata: { runtimeCommandId: "idle-repeat-3" },
    }))).toBe("rejected");

    localScheduler.dispose();
  });

  it("随机 idle 被其他真实播放打断后不会按进程生命周期永久耗尽", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const localScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();
    loaded.actions.set(
      "idle_variant",
      makeRuntimeAction({ key: "idle_variant", loopType: "once", interruptible: true }),
    );
    loaded.actions.set(
      "reset_action",
      makeRuntimeAction({
        key: "reset_action",
        loopType: "once",
        interruptible: true,
        minimumPlayMs: 0,
        interruptAfterMs: 0,
      }),
    );
    localScheduler.attachLoaded(loaded);

    for (let i = 1; i <= 3; i++) {
      const randomCommand = `idle-random-${i}`;
      expect(localScheduler.submit(makeRequest({
        actionKey: "idle_variant",
        source: EventSources.IDLE,
        priority: ActionPriorities.RANDOM_IDLE,
        interrupt: true,
        dedupeKey: "idle-variant-cycle",
        metadata: { runtimeCommandId: randomCommand },
      }))).toBe("played");
      localScheduler.notifyActionStarted("idle_variant", `pb-idle-${i}`, randomCommand);
      localScheduler.notifyActionCompleted("idle_variant", `pb-idle-${i}`, randomCommand);

      const resetCommand = `idle-reset-${i}`;
      expect(localScheduler.submit(makeRequest({
        actionKey: "reset_action",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: true,
        metadata: { runtimeCommandId: resetCommand, minimumPlayMs: "0", interruptAfterMs: "0" },
      }))).toBe("played");
      localScheduler.notifyActionStarted("reset_action", `pb-reset-${i}`, resetCommand);
      localScheduler.notifyActionCompleted("reset_action", `pb-reset-${i}`, resetCommand);
    }

    localScheduler.dispose();
  });

  it("metadata.cooldownMs 覆盖默认冷却", () => {
    const loaded = attachAndAdvance();
    const hovered = makeRuntimeAction({
      key: "hovered",
      loopType: "once",
      frameCount: 2,
      frameDurationMs: 100,
      interruptible: true,
    });
    loaded.actions.set("hovered", hovered);

    scheduler.submit(
      makeRequest({
        actionKey: "hovered",
        source: EventSources.USER_HOVER,
        priority: ActionPriorities.CLICK,
        interrupt: true,
        metadata: { cooldownMs: "100" },
      }),
    );

    const r2 = scheduler.submit(
      makeRequest({
        actionKey: "hovered",
        source: EventSources.USER_HOVER,
        priority: ActionPriorities.CLICK,
        interrupt: true,
        metadata: { cooldownMs: "100" },
      }),
    );
    expect(r2).toBe("rejected");

    raf.nextTick(200);
    raf.nextTick(200);

    const r3 = scheduler.submit(
      makeRequest({
        actionKey: "hovered",
        source: EventSources.USER_HOVER,
        priority: ActionPriorities.CLICK,
        interrupt: true,
        metadata: { cooldownMs: "100" },
      }),
    );
    expect(r3).not.toBe("rejected");
  });

  it("action-completed 事件后从队列播放下一个", () => {
    const loaded = attachAndAdvance();
    const dragged = makeRuntimeAction({
      key: "dragged",
      loopType: "once",
      frameCount: 2,
      frameDurationMs: 100,
      interruptible: true,
    });
    loaded.actions.set("dragged", dragged);
    const wave = loaded.actions.get("wave");
    if (wave) {
      wave.loopType = "once";
      wave.frameCount = 2;
      wave.frameDurationMs = 100;
    }

    scheduler.submit(
      makeRequest({
        actionKey: "dragged",
        source: EventSources.USER_DRAG,
        priority: ActionPriorities.DRAG,
        interrupt: true,
      }),
    );
    scheduler.notifyActionStarted(
      "dragged",
      "pb-action-completed",
      "test-command-dragged",
    );

    scheduler.submit(
      makeRequest({
        actionKey: "wave",
        source: EventSources.MANUAL,
        priority: ActionPriorities.EMOTION,
        interrupt: false,
        dedupeKey: "wave-1",
      }),
    );

    expect(scheduler.getQueue().length).toBe(1);

    scheduler.notifyActionCompleted(
      "dragged",
      "pb-action-completed",
      "test-command-dragged",
    );

    const completedEvents = spy.events.filter(
      (e) => e.event === "action-completed",
    );
    expect(completedEvents.length).toBeGreaterThan(0);
  });

  it("dispose 恢复 player 原始 callbacks", () => {
    const loaded = attachAndAdvance();

    scheduler.dispose();

    expect(() => scheduler.attachLoaded(loaded)).not.toThrow();
  });

  it("replacement 加载期间旧动作自然结束后，新动作失败不会恢复已结束旧动作", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const identityScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();
    loaded.actions.set(
      "first",
      makeRuntimeAction({
        key: "first",
        loopType: "loop",
        interruptible: true,
        minimumPlayMs: 0,
        interruptAfterMs: 0,
      }),
    );
    loaded.actions.set(
      "second",
      makeRuntimeAction({
        key: "second",
        loopType: "loop",
        interruptible: true,
        minimumPlayMs: 0,
        interruptAfterMs: 0,
      }),
    );

    identityScheduler.attachLoaded(loaded);
    expect(identityScheduler.submit(makeRequest({
      actionKey: "first",
      source: EventSources.EMOTION,
      priority: ActionPriorities.EMOTION,
      interrupt: true,
      metadata: { runtimeCommandId: "cmd-first" },
    }))).toBe("played");
    identityScheduler.notifyActionStarted("first", "pb-first", "cmd-first");

    expect(identityScheduler.submit(makeRequest({
      actionKey: "second",
      source: EventSources.USER_DRAG,
      priority: ActionPriorities.DRAG,
      interrupt: true,
      metadata: { runtimeCommandId: "cmd-second" },
    }))).toBe("played");

    // The old playback can end naturally while the replacement is still loading.
    identityScheduler.notifyActionCompleted("first", "pb-first", "cmd-first");
    identityScheduler.notifyActionFailed("second", "pb-second", "cmd-second");

    expect(identityScheduler.getCurrent()?.actionKey).not.toBe("first");
    identityScheduler.dispose();
  });

  it("连续 replacement 尚未首帧时保留最后一个真实播放作为回滚锚点", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const identityScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();
    for (const key of ["first", "second", "third"]) {
      loaded.actions.set(
        key,
        makeRuntimeAction({
          key,
          loopType: "loop",
          interruptible: true,
          minimumPlayMs: 0,
          interruptAfterMs: 0,
        }),
      );
    }

    identityScheduler.attachLoaded(loaded);
    expect(identityScheduler.submit(makeRequest({
      actionKey: "first",
      source: EventSources.EMOTION,
      priority: ActionPriorities.EMOTION,
      interrupt: true,
      metadata: { runtimeCommandId: "cmd-first" },
    }))).toBe("played");
    identityScheduler.notifyActionStarted("first", "pb-first", "cmd-first");

    expect(identityScheduler.submit(makeRequest({
      actionKey: "second",
      source: EventSources.USER_DRAG,
      priority: ActionPriorities.DRAG,
      interrupt: true,
      metadata: { runtimeCommandId: "cmd-second" },
    }))).toBe("played");

    expect(identityScheduler.submit(makeRequest({
      actionKey: "third",
      source: EventSources.SYSTEM,
      priority: ActionPriorities.DRAG + 10,
      interrupt: true,
      metadata: { runtimeCommandId: "cmd-third" },
    }))).toBe("played");

    // Neither replacement reached a Renderer-confirmed first frame. When the
    // newest replacement fails, Scheduler must mirror Renderer rollback to A,
    // not lose the original playback or restore the never-started B.
    identityScheduler.notifyActionFailed("third", "", "cmd-third");
    expect(identityScheduler.getCurrent()?.actionKey).toBe("first");
    expect(identityScheduler.isCurrentPlaybackStarted()).toBe(true);

    identityScheduler.dispose();
  });

  it("晚到的旧 playback 终态不会清除已经切换的新动作", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const identityScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();
    loaded.actions.set(
      "first",
      makeRuntimeAction({ key: "first", loopType: "loop", interruptible: true }),
    );
    loaded.actions.set(
      "second",
      makeRuntimeAction({ key: "second", loopType: "loop", interruptible: true }),
    );

    identityScheduler.attachLoaded(loaded);
    raf.nextTick(500);
    expect(
      identityScheduler.submit(
        makeRequest({
          actionKey: "first",
          source: EventSources.EMOTION,
          priority: ActionPriorities.EMOTION,
          interrupt: true,
          metadata: { runtimeCommandId: "cmd-first" },
        }),
      ),
    ).toBe("played");
    raf.nextTick(500);
    expect(
      identityScheduler.submit(
        makeRequest({
          actionKey: "second",
          source: EventSources.USER_DRAG,
          priority: ActionPriorities.DRAG,
          interrupt: true,
          metadata: { runtimeCommandId: "cmd-second" },
        }),
      ),
    ).toBe("played");

    expect(identityScheduler.getCurrent()?.actionKey).toBe("second");
    identityScheduler.notifyActionInterrupted("first", "test-playback-2", "cmd-first");
    identityScheduler.notifyActionCompleted("first", "test-playback-2", "cmd-first");
    expect(identityScheduler.getCurrent()?.actionKey).toBe("second");

    identityScheduler.dispose();
  });

  it("同名默认循环动作在未首帧被同键动作替换后不会反复重派", () => {
    const identityPlayer = new IdentitySchedulerTestPlayer();
    const switchSpy = vi.spyOn(identityPlayer, "switchAction");
    const identityScheduler = new DesktopPetActionScheduler(identityPlayer);
    const loaded = makeLoadedInstallation();

    identityScheduler.attachLoaded(loaded);
    expect(switchSpy).toHaveBeenCalledTimes(1);

    expect(
      identityScheduler.submit(
        makeRequest({
          actionKey: "land",
          source: EventSources.AUTONOMOUS,
          priority: ActionPriorities.FALL,
          interrupt: true,
        }),
      ),
    ).toBe("fallback");
    expect(switchSpy).toHaveBeenCalledTimes(2);

    identityScheduler.notifyActionStarted("idle", "pb-idle-1", "test-command-1");
    identityScheduler.notifyActionCompleted("idle", "pb-idle-2", "test-command-2");

    expect(switchSpy).toHaveBeenCalledTimes(2);
    expect(identityScheduler.getCurrent()?.actionKey).toBe("idle");
    expect(identityScheduler.isCurrentPlaybackStarted()).toBe(true);

    identityScheduler.dispose();
  });

});
