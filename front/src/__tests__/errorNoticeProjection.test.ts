import { describe, expect, it } from "vitest";
import {
  formatTurnErrorDetail,
  projectTurnErrorNotice,
} from "../conversation/rendering/errorNoticeProjection";

describe("error notice projection", () => {
  it("deduplicates identical diagnostic fields while keeping distinct causes and originalPayload", () => {
    const shared = "模型生成对话回复失败: API 返回 400: invalid_request_error";
    const turn = {
      items: [{
        type: "error",
        errorCode: "task_execution_failed",
        resultJson: JSON.stringify({
          errorCode: "task_execution_failed",
          stage: "execution",
          userMessage: shared,
          internalMessage: shared,
          message: shared,
          error: shared,
          detail: shared,
          cause: `${shared}\nAPI 返回 400: invalid_request_error`,
          rawError: shared,
          retryable: true,
        }),
      }],
    };

    const notice = projectTurnErrorNotice(turn);
    expect(notice.summary).toBe(shared);
    expect(notice.metadata).toEqual([
      { key: "errorCode", value: "task_execution_failed" },
      { key: "stage", value: "execution" },
    ]);
    expect(notice.hasDetails).toBe(true);
    expect(notice.rawDetail).toContain("originalPayload:");
    expect(notice.rawDetail).toContain(shared);

    const detail = formatTurnErrorDetail(turn);
    expect(detail.match(/userMessage:/g)?.length ?? 0).toBe(1);
    expect(detail).not.toContain("internalMessage:");
    expect(detail).not.toContain("rawError:");
    expect(detail).toContain("cause:");
    expect(detail).toContain("originalPayload:");
  });

  it("preserves distinct cause and rawError fields", () => {
    const turn = {
      items: [{
        type: "error",
        errorCode: "tool_execution_failed",
        resultJson: JSON.stringify({
          provider: "test",
          errorCode: "tool_execution_failed",
          message: "tool execution cancelled",
          cause: { message: "inner failure" },
          rawError: "Bad state: inner failure",
        }),
      }],
    };
    const detail = formatTurnErrorDetail(turn);
    expect(detail).toContain("provider: test");
    expect(detail).toContain("errorCode: tool_execution_failed");
    expect(detail).toContain("cause:");
    expect(detail).toContain("rawError: Bad state: inner failure");
    expect(detail).toContain("originalPayload:");
  });

  it("returns plain fallback notice without extra payload when no error item exists", () => {
    const notice = projectTurnErrorNotice(undefined, "设备对话写入失败: connection refused");
    expect(notice.summary).toBe("设备对话写入失败: connection refused");
    expect(notice.metadata).toEqual([]);
    expect(notice.hasDetails).toBe(false);
    expect(notice.rawDetail).toBe("设备对话写入失败: connection refused");
  });
});
