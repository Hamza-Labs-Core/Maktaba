import { describe, it, expect, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { cachedAnswer } from "./pageCache";
import { usePageData } from "./usePageData";

vi.mock("./auth", () => ({ useOptionalAuth: () => ({ user: { id: "u1" } }) }));

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

describe("usePageData", () => {
  it("a read that started before a change never overwrites it", async () => {
    const read = deferred<{ name: string }>();
    const { result } = renderHook(() => usePageData("account:profile", () => read.promise));
    act(() => result.current.setData({ name: "new" }));
    await act(async () => read.resolve({ name: "old" }));
    expect(result.current.data).toEqual({ name: "new" });
    expect(cachedAnswer("u1", "account:profile")).toEqual({ name: "new" });
  });

  it("a change made after the page moved to another key is dropped, not kept under the old one", async () => {
    const { result, rerender } = renderHook(
      ({ k }: { k: string }) => usePageData(k, () => Promise.resolve({ title: k })),
      { initialProps: { k: "video:a" } }
    );
    await waitFor(() => expect(result.current.data).toEqual({ title: "video:a" }));
    const stale = result.current.setData;
    rerender({ k: "video:b" });
    await waitFor(() => expect(result.current.data).toEqual({ title: "video:b" }));
    act(() => stale((cur) => cur && { ...cur, title: "renamed a" }));
    expect(result.current.data).toEqual({ title: "video:b" });
    expect(cachedAnswer("u1", "video:a")).toEqual({ title: "video:a" });
  });

  it("of two reads under way the one begun last wins, whichever answers last", async () => {
    const answers: ((v: { n: number }) => void)[] = [];
    const { result } = renderHook(() =>
      usePageData<{ n: number }>("hub:a", () => new Promise((r) => answers.push(r)))
    );
    // refresh begun after the first read, answered before it
    act(() => result.current.refresh());
    await act(async () => answers[1]({ n: 2 }));
    await act(async () => answers[0]({ n: 1 }));
    expect(result.current.data).toEqual({ n: 2 });
    // and a reload begun after a refresh
    act(() => result.current.refresh());
    act(() => result.current.reload());
    await act(async () => answers[3]({ n: 4 }));
    await act(async () => answers[2]({ n: 3 }));
    expect(result.current.data).toEqual({ n: 4 });
    expect(cachedAnswer("u1", "hub:a")).toEqual({ n: 4 });
  });

  it("a failed refresh leaves the page as it is", async () => {
    let fail = false;
    const { result } = renderHook(() =>
      usePageData("hub:b", () => (fail ? Promise.reject(new Error("down")) : Promise.resolve(1)))
    );
    await waitFor(() => expect(result.current.data).toBe(1));
    fail = true;
    await act(async () => result.current.refresh());
    expect(result.current.data).toBe(1);
    expect(result.current.err).toBeNull();
  });
});
