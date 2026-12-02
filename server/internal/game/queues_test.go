package game_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"librehold/internal/game"
	"librehold/internal/game/gametest"
)

func blockerKinds(bs []game.Blocker) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.Kind()
	}
	return out
}

func mustBuild(t *testing.T, w game.World, v *game.Village, b game.BuildingID) *game.BuildJob {
	t.Helper()
	job, err := game.EnqueueBuild(w, game.PlayerID(v.OwnerID), v.ID, b)
	if err != nil {
		t.Fatalf("EnqueueBuild %s: %v", b, err)
	}
	return job
}

func advance(t *testing.T, w *gametest.MemWorld, until int64) {
	t.Helper()
	if err := gametest.Advance(w, until); err != nil {
		t.Fatal(err)
	}
}

func TestQueue(t *testing.T) {
	t.Run("an order takes resources and schedules the time", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		job := mustBuild(t, w, v, game.BWood)
		if v.Resources != (game.Resources{Wood: 450, Clay: 440, Iron: 460}) {
			t.Fatalf("resources %+v", v.Resources)
		}
		if job.TargetLevel != 1 || job.StartedAt != 0 || job.CompletesAt != game.BuildTimeMs(game.BWood, 1, 1, 1) {
			t.Fatalf("job %+v", job)
		}
	})

	t.Run("the second job starts after the first; the third is blocked (2 slots)", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		a := mustBuild(t, w, v, game.BWood)
		b := mustBuild(t, w, v, game.BWood)
		if b.TargetLevel != 2 || b.StartedAt != a.CompletesAt || b.CompletesAt != a.CompletesAt+game.BuildTimeMs(game.BWood, 2, 1, 1) {
			t.Fatalf("b %+v a %+v", b, a)
		}
		if !slices.Contains(blockerKinds(game.CheckBuild(w, v, game.BClay).Blockers), "queueFull") {
			t.Fatal("no queueFull")
		}
		if _, err := game.EnqueueBuild(w, "h1", v.ID, game.BClay); err == nil {
			t.Fatal("third build accepted")
		}
	})

	t.Run("requirements, max level, resources, population", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		if !slices.Contains(blockerKinds(game.CheckBuild(w, v, game.BBarracks).Blockers), "requirements") {
			t.Fatal("barracks requirements")
		}
		v.Buildings[game.BStatue] = 1
		if !slices.Contains(blockerKinds(game.CheckBuild(w, v, game.BStatue).Blockers), "maxLevel") {
			t.Fatal("statue max")
		}
		v.Resources = game.Resources{}
		res := game.CheckBuild(w, v, game.BWood)
		var missing any
		for _, b := range res.Blockers {
			if b.Kind() == "resources" {
				missing = b["missing"]
			}
		}
		if missing != (game.Resources{Wood: 50, Clay: 60, Iron: 40}) {
			t.Fatalf("missing %v", missing)
		}
		v.Resources = game.Resources{Wood: 99999, Clay: 99999, Iron: 99999}
		v.Buildings[game.BFarm] = 1
		v.Buildings[game.BMain] = 30
		if !slices.Contains(blockerKinds(game.CheckBuild(w, v, game.BMain).Blockers), "maxLevel") {
			t.Fatal("main max")
		}
		v.Buildings[game.BMain] = 3
		v.Buildings[game.BBarracks] = 25
		v.Buildings[game.BSmithy] = 20
		v.Buildings[game.BMarket] = 25
		if game.VillagePopulationUsed(v) <= 240 {
			t.Fatalf("pop %d", game.VillagePopulationUsed(v))
		}
		if !slices.Contains(blockerKinds(game.CheckBuild(w, v, game.BWood).Blockers), "population") {
			t.Fatal("population")
		}
	})

	t.Run("completion via advance raises level, points and production", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		job := mustBuild(t, w, v, game.BWood)
		before := v.Points
		advance(t, w, job.CompletesAt-1)
		if v.Buildings[game.BWood] != 0 {
			t.Fatal("built early")
		}
		advance(t, w, job.CompletesAt)
		if v.Buildings[game.BWood] != 1 || len(v.BuildQueue) != 0 || v.Points != before+6 || v.Points != game.VillagePoints(v.Buildings) {
			t.Fatalf("after completion: wood %d queue %d points %d", v.Buildings[game.BWood], len(v.BuildQueue), v.Points)
		}
		woodAtCompletion := v.Resources.Wood
		advance(t, w, job.CompletesAt+game.MsPerHour)
		game.Touch(w, v)
		if math.Abs(v.Resources.Wood-(woodAtCompletion+35)) > 1e-5 {
			t.Fatalf("wood %v, want %v", v.Resources.Wood, woodAtCompletion+35)
		}
	})

	t.Run("queued jobs run one after another and unlock requirements", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{Wood: 5000, Clay: 5000, Iron: 5000}
		mustBuild(t, w, v, game.BMain)
		mustBuild(t, w, v, game.BMain)
		advance(t, w, 10*game.MsPerHour)
		if v.Buildings[game.BMain] != 3 {
			t.Fatalf("main %d", v.Buildings[game.BMain])
		}
		if slices.Contains(blockerKinds(game.CheckBuild(w, v, game.BBarracks).Blockers), "requirements") {
			t.Fatal("barracks still blocked")
		}
	})

	t.Run("cancelling: 100 % for a waiting job, 90 % for a started one, later jobs' levels drop", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{Wood: 1000, Clay: 1000, Iron: 1000}
		a := mustBuild(t, w, v, game.BWood)
		b := mustBuild(t, w, v, game.BWood)
		costA, costB := game.BuildCost(game.BWood, 1), game.BuildCost(game.BWood, 2)
		afterQueue := v.Resources
		refundB, err := game.CancelBuild(w, "h1", v.ID, b.ID)
		if err != nil || refundB != costB || v.Resources.Wood != afterQueue.Wood+costB.Wood {
			t.Fatalf("refund %+v err %v wood %v", refundB, err, v.Resources.Wood)
		}
		c := mustBuild(t, w, v, game.BWood)
		if c.TargetLevel != 2 {
			t.Fatalf("c level %d", c.TargetLevel)
		}
		advance(t, w, 1000)
		refundA, err := game.CancelBuild(w, "h1", v.ID, a.ID)
		if err != nil || refundA.Wood != math.Floor(costA.Wood*0.9) {
			t.Fatalf("refund %+v err %v", refundA, err)
		}
		if len(v.BuildQueue) != 1 || v.BuildQueue[0].TargetLevel != 1 || v.BuildQueue[0].StartedAt != 1000 {
			t.Fatalf("queue %+v", v.BuildQueue)
		}
	})

	t.Run("demolition: half the time, frees population, town hall min. 1", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Buildings[game.BWood] = 5
		popBefore := game.VillagePopulationUsed(v)
		job, err := game.EnqueueDemolish(w, "h1", v.ID, game.BWood)
		if err != nil {
			t.Fatal(err)
		}
		if job.TargetLevel != 4 || job.CompletesAt-job.StartedAt != int64(math.Round(float64(game.BuildTimeMs(game.BWood, 5, 1, 1))/2)) {
			t.Fatalf("job %+v", job)
		}
		advance(t, w, job.CompletesAt)
		if v.Buildings[game.BWood] != 4 || game.VillagePopulationUsed(v) >= popBefore {
			t.Fatal("demolish not applied")
		}
		if _, err := game.EnqueueDemolish(w, "h1", v.ID, game.BMain); err == nil {
			t.Fatal("main demolished to 0")
		}
	})

	t.Run("offline: one jump vs 1000 steps with a build queue gives identical state", func(t *testing.T) {
		build := func() (*gametest.MemWorld, *game.Village) {
			w, v := gametest.NewTestWorld(12345)
			v.Resources = game.Resources{Wood: 900, Clay: 900, Iron: 900}
			mustBuild(t, w, v, game.BWood)
			mustBuild(t, w, v, game.BClay)
			return w, v
		}
		wa, va := build()
		wb, vb := build()
		total := 2 * game.MsPerDay
		advance(t, wa, total)
		for i := int64(1); i <= 1000; i++ {
			advance(t, wb, total*i/1000)
			game.Touch(wb, vb)
		}
		game.Touch(wa, va)
		if va.Buildings != vb.Buildings || va.Points != vb.Points {
			t.Fatal("buildings differ")
		}
		if math.Abs(va.Resources.Wood-vb.Resources.Wood) > 1e-4 || math.Abs(va.Resources.Clay-vb.Resources.Clay) > 1e-4 ||
			math.Abs(va.Resources.Iron-vb.Resources.Iron) > 1e-4 {
			t.Fatalf("jump %+v steps %+v", va.Resources, vb.Resources)
		}
	})

	t.Run("build time uses the town hall level after queued town hall upgrades", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{Wood: 5000, Clay: 5000, Iron: 5000}
		m := mustBuild(t, w, v, game.BMain)
		wj := mustBuild(t, w, v, game.BWood)
		if wj.CompletesAt-wj.StartedAt != game.BuildTimeMs(game.BWood, 1, 2, 1) || m.CompletesAt-m.StartedAt != game.BuildTimeMs(game.BMain, 2, 1, 1) {
			t.Fatalf("m %+v w %+v", m, wj)
		}
	})

	t.Run("changing world speed mid-queue: the building completes exactly once", func(t *testing.T) {
		w, v := gametest.NewTestWorld(1)
		v.Resources = game.Resources{Wood: 1e6, Clay: 1e6, Iron: 1e6}
		before := v.Buildings
		mustBuild(t, w, v, game.BWood)
		mustBuild(t, w, v, game.BClay)
		advance(t, w, w.Now()+10*game.MsPerMinute)
		w.Config().WorldSpeed = 4
		game.RescheduleBuildQueue(v, w.Now(), w.Config())
		game.ScheduleBuildHead(w, v)
		advance(t, w, w.Now()+2*game.MsPerDay)
		if v.Buildings[game.BWood] != before[game.BWood]+1 || v.Buildings[game.BClay] != before[game.BClay]+1 || len(v.BuildQueue) != 0 {
			t.Fatalf("wood %d clay %d queue %d", v.Buildings[game.BWood], v.Buildings[game.BClay], len(v.BuildQueue))
		}
	})

	t.Run("a ×2 build multiplier halves build time only on its own side", func(t *testing.T) {
		w, human := gametest.NewTestWorld(5)
		w.Config().HumanModifiers.Building = 2
		gametest.NewBotPlayer(w, "bot_test")
		bot := gametest.AddStartVillage(w, "bot_test", 102, 100)
		bot.Buildings = human.Buildings
		for _, v := range []*game.Village{human, bot} {
			v.Resources = game.Resources{Wood: 1e6, Clay: 1e6, Iron: 1e6}
		}
		jh := mustBuild(t, w, human, game.BWood)
		jb := mustBuild(t, w, bot, game.BWood)
		if jh.CompletesAt-jh.StartedAt != int64(math.Round(float64(jb.CompletesAt-jb.StartedAt)/2)) {
			t.Fatalf("human %d bot %d", jh.CompletesAt-jh.StartedAt, jb.CompletesAt-jb.StartedAt)
		}
	})
}

func TestEnqueueBuildRejectsForeignVillage(t *testing.T) {
	w, v := gametest.NewTestWorld(12345)
	gametest.NewHumanPlayer(w, "h2")
	_, err := game.EnqueueBuild(w, "h2", v.ID, game.BWood)
	var be *game.BlockedError
	if !errors.As(err, &be) || !be.HasKind("notOwner") {
		t.Fatalf("err %v", err)
	}
	if len(v.BuildQueue) != 0 || v.Resources.Wood != 500 {
		t.Fatalf("queue %d wood %v", len(v.BuildQueue), v.Resources.Wood)
	}
	for _, op := range []func() error{
		func() error { _, err := game.EnqueueDemolish(w, "h2", v.ID, game.BWood); return err },
		func() error { _, err := game.CancelBuild(w, "h2", v.ID, "b_1"); return err },
	} {
		if err := op(); !errors.As(err, &be) || !be.HasKind("notOwner") {
			t.Fatalf("err %v", err)
		}
	}
}

// The reported exploit: a demolition in front of a build of the same building. Cancelling the demolition
// rewrote the build's target a level higher, and the refund was priced from that rewritten target, so a player
// got back more than they paid while the village stayed exactly as it was.
func TestCancelBuildRefundsWhatWasPaid(t *testing.T) {
	// share is what a refund may be: the ratio of the price that was paid, rounded down.
	share := func(r game.Resources, ratio float64) game.Resources {
		return game.Resources{
			Wood: math.Floor(r.Wood * ratio),
			Clay: math.Floor(r.Clay * ratio),
			Iron: math.Floor(r.Iron * ratio),
		}
	}

	t.Run("cancelling a demolition does not raise a queued build's refund", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{Wood: 1e6, Clay: 1e6, Iron: 1e6}
		v.Buildings[game.BWood] = 10
		me := game.PlayerID(v.OwnerID)

		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
			t.Fatal(err)
		}
		build := mustBuild(t, w, v, game.BWood)
		if build.TargetLevel != 10 {
			t.Fatalf("build target %d", build.TargetLevel)
		}
		paid := build.Cost

		if _, err := game.CancelBuild(w, me, v.ID, v.BuildQueue[0].ID); err != nil {
			t.Fatal(err)
		}
		if v.BuildQueue[0].TargetLevel != 11 {
			t.Fatalf("the build's target should still shift to 11, got %d", v.BuildQueue[0].TargetLevel)
		}
		// The build is at the head now, so it keeps the started share of what it was charged — not of 11.
		refund, err := game.CancelBuild(w, me, v.ID, v.BuildQueue[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if want := share(paid, game.BuildingBalance.CancelRefundStarted); refund != want {
			t.Fatalf("refund %+v, want %+v (paid %+v for level 10)", refund, want, paid)
		}
		if v.Buildings[game.BWood] != 10 {
			t.Fatalf("wood level %d", v.Buildings[game.BWood])
		}
	})

	t.Run("cancelling a build does not lower a later build's refund", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{Wood: 1e6, Clay: 1e6, Iron: 1e6}
		v.Buildings[game.BWood] = 10
		me := game.PlayerID(v.OwnerID)

		a := mustBuild(t, w, v, game.BWood)
		b := mustBuild(t, w, v, game.BWood)
		if a.Cost == b.Cost {
			t.Fatalf("the two jobs should have cost different amounts: %+v %+v", a.Cost, b.Cost)
		}
		if _, err := game.CancelBuild(w, me, v.ID, a.ID); err != nil {
			t.Fatal(err)
		}
		// b's target dropped to 11, but it is refunded the price it paid for 12.
		refund, err := game.CancelBuild(w, me, v.ID, v.BuildQueue[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if want := share(b.Cost, game.BuildingBalance.CancelRefundStarted); refund != want {
			t.Fatalf("refund %+v, want %+v (paid %+v for level 12)", refund, want, b.Cost)
		}
	})

	t.Run("a job saved before the cost was stored refunds its old price", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{}
		// A queue stored before BuildJob.Cost existed carries no cost, and is still waiting its turn.
		v.BuildQueue = []game.BuildJob{{
			ID: "b_old", Building: game.BWood, TargetLevel: 4, Kind: "build", StartedAt: 1,
		}}
		want := share(game.BuildCost(game.BWood, 4), game.BuildingBalance.CancelRefundQueued)
		refund, err := game.CancelBuild(w, game.PlayerID(v.OwnerID), v.ID, "b_old")
		if err != nil || refund != want || v.Resources.Wood != want.Wood {
			t.Fatalf("refund %+v want %+v err %v wood %v", refund, want, err, v.Resources.Wood)
		}
	})
}

// A cancellation may not leave a waiting job above its building's maximum level: before this, a demolition in
// front of a build at the cap pushed the build to max+1 and it completed there.
func TestCancelBuildRefusesToPassMaxLevel(t *testing.T) {
	setup := func(t *testing.T) (*gametest.MemWorld, *game.Village) {
		t.Helper()
		w, v := gametest.NewTestWorld(12345)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWood] = game.BuildingDefs[game.BWood].MaxLevel
		v.Buildings[game.BFarm] = 30 // room for the population the build reserves
		return w, v
	}

	t.Run("a waiting demolition in front of a build at the cap is refused", func(t *testing.T) {
		w, v := setup(t)
		me := game.PlayerID(v.OwnerID)
		// Three slots, so a build of another building can run first and leave the demolition waiting its turn.
		w.Player(me).BuildQueueSlots = 3
		mustBuild(t, w, v, game.BClay)
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
			t.Fatal(err)
		}
		build := mustBuild(t, w, v, game.BWood)
		demolish := v.BuildQueue[1].ID

		_, err := game.CancelBuild(w, me, v.ID, demolish)
		var be *game.BlockedError
		if !errors.As(err, &be) || !be.HasKind("maxLevelHeld") || be.Blockers[0]["building"] != "wood" {
			t.Fatalf("err %v, want a maxLevelHeld refusal naming the building", err)
		}
		if len(v.BuildQueue) != 3 || v.BuildQueue[1].ID != demolish || v.BuildQueue[2].ID != build.ID {
			t.Fatalf("the queue changed on a refused cancel: %+v", v.BuildQueue)
		}
	})

	// The reported half: with the default two slots the demolition is the head of the queue, so it has always
	// "started". Refusing only a job still waiting its turn left this open in every ordinary village: the build
	// was rewritten to max+1 and then completed there.
	t.Run("a demolition at the head of a full default queue is refused too", func(t *testing.T) {
		w, v := setup(t)
		me := game.PlayerID(v.OwnerID)
		if slots := game.BuildQueueSlotsFor(w, w.Player(me)); slots != 2 {
			t.Fatalf("slots %d, want the default 2", slots)
		}
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
			t.Fatal(err)
		}
		build := mustBuild(t, w, v, game.BWood)
		advance(t, w, 1) // the demolition is the head and has started
		demolish := v.BuildQueue[0].ID

		_, err := game.CancelBuild(w, me, v.ID, demolish)
		var be *game.BlockedError
		if !errors.As(err, &be) || !be.HasKind("maxLevelHeld") {
			t.Fatalf("err %v, want a maxLevelHeld refusal", err)
		}
		if len(v.BuildQueue) != 2 || v.BuildQueue[0].ID != demolish || v.BuildQueue[1].ID != build.ID {
			t.Fatalf("the queue changed on a refused cancel: %+v", v.BuildQueue)
		}
		if v.Buildings[game.BWood] != game.BuildingDefs[game.BWood].MaxLevel {
			t.Fatalf("wood level %d", v.Buildings[game.BWood])
		}
	})

	// Nothing to refuse when the later job has room: the shift is how a queue stays contiguous.
	t.Run("a demolition in front of a build below the cap is still cancellable", func(t *testing.T) {
		w, v := setup(t)
		me := game.PlayerID(v.OwnerID)
		v.Buildings[game.BWood] = 5
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
			t.Fatal(err)
		}
		build := mustBuild(t, w, v, game.BWood)
		if _, err := game.CancelBuild(w, me, v.ID, v.BuildQueue[0].ID); err != nil {
			t.Fatalf("cancel refused below the cap: %v", err)
		}
		if len(v.BuildQueue) != 1 || v.BuildQueue[0].ID != build.ID || v.BuildQueue[0].TargetLevel != 6 {
			t.Fatalf("queue %+v", v.BuildQueue)
		}
	})
}
