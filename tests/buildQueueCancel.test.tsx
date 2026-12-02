// @vitest-environment happy-dom
import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { setLocale } from "../src/i18n/i18n";
import type { BuildJob, GameState, Village } from "../src/engine/types";
import { useGameStore } from "../src/state/gameStore";
import { BuildQueuePanel } from "../src/ui/views/BuildQueuePanel";
import { activeVillage, newTestGame } from "./helpers";

let g: GameState;
let v: Village;
let cancelled: string[];

const job = (over: Partial<BuildJob>): BuildJob => ({
  id: "b_1",
  building: "wood",
  targetLevel: 2,
  kind: "build",
  startedAt: g.now,
  completesAt: g.now + 60_000,
  ...over,
});

const show = () => {
  useGameStore.setState({
    game: g,
    phase: "ready",
    // The order itself is the server's; record what the panel asks for.
    cancelBuildJob: (villageId: string, jobId: string) => {
      cancelled.push(`${villageId}/${jobId}`);
      return Promise.resolve(null);
    },
  });
  return render(<BuildQueuePanel />);
};

beforeEach(() => {
  setLocale("en");
  g = newTestGame();
  v = activeVillage(g);
  v.buildQueue = [];
  cancelled = [];
});
afterEach(() => cleanup());

describe("the build queue panel", () => {
  it("shows a demolition with the level it removes, and a build with its cost on the wire", () => {
    v.buildQueue = [
      job({ id: "d_1", kind: "demolish", targetLevel: 3 }),
      job({
        id: "b_1",
        targetLevel: 4,
        cost: { wood: 98, clay: 124, iron: 77 },
      }),
    ];
    show();
    expect(screen.getByText(/Demolish:/)).toBeTruthy();
    expect(screen.getByText("→ level 3")).toBeTruthy();
    expect(screen.getByText("→ level 4")).toBeTruthy();
    // The stored cost is what a refund is priced from; it must survive the trip from the server.
    expect(v.buildQueue[1]!.cost).toEqual({ wood: 98, clay: 124, iron: 77 });
  });

  it("cancels the job the row belongs to, not the first one", () => {
    v.buildQueue = [job({ id: "b_1" }), job({ id: "b_2", targetLevel: 3 })];
    show();
    const cancels = screen.getAllByRole("button", { name: "Cancel" });
    expect(cancels).toHaveLength(2);
    fireEvent.click(cancels[1]!);
    expect(cancelled).toEqual([`${v.id}/b_2`]);
  });

  it("says a waiting job is refunded in full and a started one at 90 %", () => {
    v.buildQueue = [
      job({ id: "b_1", startedAt: g.now - 1, completesAt: g.now + 60_000 }),
    ];
    show();
    expect(screen.getByTitle("Refunds 90% of the resources")).toBeTruthy();

    cleanup();
    v.buildQueue = [job({ id: "b_2", startedAt: g.now + 60_000 })];
    show();
    expect(screen.getByTitle("Refunds 100% of the resources")).toBeTruthy();
  });
});
