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

// Damage from a raid (catapults, rams) lands on the building underneath a queue. The queue is a plan of absolute
// levels, so a job queued before the damage may no longer describe what the building will be: a build would skip
// the levels it was meant to pass through (or resurrect a battered building), and a demolition would rebuild what
// was just knocked down. Damage reconciles the queue: builds are re-priced to the level they now reach, demolitions
// that the damage has made pointless are dropped and refunded.
func TestDamageReconcilesBuildQueue(t *testing.T) {
	// fiveBuilds queues n builds of b on a village whose b is at from.
	fiveBuilds := func(t *testing.T, b game.BuildingID, from int, n int) (*gametest.MemWorld, *game.Village) {
		t.Helper()
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[b] = from
		w.Player(me).BuildQueueSlots = n + 1
		for i := 0; i < n; i++ {
			mustBuild(t, w, v, b)
		}
		return w, v
	}

	t.Run("a build the damage passed is re-priced to the level it now reaches", func(t *testing.T) {
		w, v := fiveBuilds(t, game.BWood, 10, 5)
		paid := v.BuildQueue[0].Cost.Wood

		// Catapults take wood 10 -> 4. The queued builds 11..15 now mean 5..9.
		game.ApplyBuildingDamage(w, v, game.BWood, 10, 4)
		want := []int{5, 6, 7, 8, 9}
		if len(v.BuildQueue) != len(want) {
			t.Fatalf("queue %+v", v.BuildQueue)
		}
		for i, j := range v.BuildQueue {
			if j.TargetLevel != want[i] {
				t.Fatalf("job %d targets %d, want %d", i, j.TargetLevel, want[i])
			}
		}
		// The first job now buys a cheaper level, so it is charged the cheaper price.
		first := v.BuildQueue[0]
		if first.Cost != game.BuildCost(game.BWood, 5) {
			t.Fatalf("first job cost %+v, want the level-5 price", first.Cost)
		}
		if first.Cost.Wood >= paid {
			t.Fatalf("cost did not fall: %v -> %v", paid, first.Cost.Wood)
		}
	})

	t.Run("a build the damage passed is refunded the difference, not the whole price", func(t *testing.T) {
		w, v := fiveBuilds(t, game.BWood, 10, 1)
		v.Resources = game.Resources{Wood: 0, Clay: 0, Iron: 0}
		before := v.BuildQueue[0].Cost

		game.ApplyBuildingDamage(w, v, game.BWood, 10, 4)
		after := v.BuildQueue[0].Cost
		want := game.Resources{
			Wood: before.Wood - after.Wood,
			Clay: before.Clay - after.Clay,
			Iron: before.Iron - after.Iron,
		}
		if v.Resources != want {
			t.Fatalf("refund %+v, want the difference %+v", v.Resources, want)
		}
		if after != game.BuildCost(game.BWood, 5) {
			t.Fatalf("re-priced to %+v", after)
		}
	})

	t.Run("a demolition the damage made pointless is dropped and refunded", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWood] = 10
		w.Player(me).BuildQueueSlots = 6
		for i := 0; i < 5; i++ {
			if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
				t.Fatal(err)
			}
		}
		v.Resources = game.Resources{Wood: 0, Clay: 0, Iron: 0}

		// Catapults take wood 10 -> 4, so demolishing down to 5 is pointless.
		refund := game.ApplyBuildingDamage(w, v, game.BWood, 10, 4)
		if len(v.BuildQueue) != 0 {
			t.Fatalf("demolitions left in the queue: %+v", v.BuildQueue)
		}
		if refund != (game.Resources{}) || v.Resources != (game.Resources{}) {
			t.Fatalf("a demolition costs nothing, so nothing to refund: %+v", v.Resources)
		}
		if v.Buildings[game.BWood] != 4 {
			t.Fatalf("wood %d", v.Buildings[game.BWood])
		}
	})

	t.Run("a demolition still above the damaged level is kept and re-targeted", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWood] = 10
		w.Player(me).BuildQueueSlots = 6
		for i := 0; i < 5; i++ {
			if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
				t.Fatal(err)
			}
		}

		// Catapults take wood 10 -> 7: the demolitions to 9, 8 and 7 are pointless, 6 and 5 are not.
		game.ApplyBuildingDamage(w, v, game.BWood, 10, 7)
		if len(v.BuildQueue) != 2 {
			t.Fatalf("queue %+v", v.BuildQueue)
		}
		if v.BuildQueue[0].TargetLevel != 6 || v.BuildQueue[1].TargetLevel != 5 {
			t.Fatalf("targets %d, %d", v.BuildQueue[0].TargetLevel, v.BuildQueue[1].TargetLevel)
		}
	})

	t.Run("the wall is reconciled through the same path", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWall] = 15
		v.Buildings[game.BBarracks] = 5
		w.Player(me).BuildQueueSlots = 3
		mustBuild(t, w, v, game.BWall)
		mustBuild(t, w, v, game.BWall)

		// 500 rams flatten the wall. It has no floor, so it lands at 0, and the two queued builds now mean 1
		// and 2 rather than 16 and 17 — they no longer skip the levels the rams took.
		game.ApplyBuildingDamage(w, v, game.BWall, 15, 0)
		if v.Buildings[game.BWall] != 0 {
			t.Fatalf("wall %d, want 0", v.Buildings[game.BWall])
		}
		if len(v.BuildQueue) != 2 || v.BuildQueue[0].TargetLevel != 1 || v.BuildQueue[1].TargetLevel != 2 {
			t.Fatalf("queue %+v", v.BuildQueue)
		}
	})

	t.Run("a queue for another building is left alone", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWood], v.Buildings[game.BClay] = 10, 10
		w.Player(me).BuildQueueSlots = 3
		mustBuild(t, w, v, game.BClay)
		before := v.BuildQueue[0]

		game.ApplyBuildingDamage(w, v, game.BWood, 10, 4)
		if len(v.BuildQueue) != 1 || v.BuildQueue[0].TargetLevel != before.TargetLevel || v.BuildQueue[0].Cost != before.Cost {
			t.Fatalf("the clay job changed: %+v", v.BuildQueue)
		}
	})
}

// No path may leave a building below its own floor: 1 for the town hall, 0 for everything else. A raid, a
// demolition and a conquest all have to agree, and a queued demolition must not be able to take the last level.
func TestBuildingLevelsNeverBelowTheFloor(t *testing.T) {
	t.Run("catapults stop at the floor for every building", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		for _, b := range game.BuildingOrder {
			v.Buildings[b] = 5
		}
		for _, b := range game.BuildingOrder {
			game.ApplyBuildingDamage(w, v, b, 5, 0)
		}
		for _, b := range game.BuildingOrder {
			if v.Buildings[b] < game.MinLevel(b) {
				t.Fatalf("%s at %d, below its floor of %d", b, v.Buildings[b], game.MinLevel(b))
			}
		}
	})

	t.Run("a level-1 building can be un-built, the town hall cannot", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWood], v.Buildings[game.BMain] = 1, 1
		w.Player(me).BuildQueueSlots = 6
		if !game.CanDemolish(w, v, game.BWood) {
			t.Fatal("a level-1 lumber mill must be demolishable")
		}
		if game.CanDemolish(w, v, game.BMain) {
			t.Fatal("the town hall must not be demolishable at level 1")
		}
	})

	t.Run("a queued demolition cannot take the town hall's last level", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BMain] = 3
		w.Player(me).BuildQueueSlots = 6
		// Two demolitions: 3 -> 2 -> 1. A third would go to 0.
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BMain); err != nil {
			t.Fatal(err)
		}
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BMain); err != nil {
			t.Fatal(err)
		}
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BMain); err == nil {
			t.Fatal("a third demolition was accepted and would reach 0")
		}
	})
}

// A raid that batters a building with queued builds must tell the defender what came back, and only the defender.
// The victim is a second human, so the report has someone to reach.
func TestDamageRefundReachesTheDefenderReport(t *testing.T) {
	w, v := gametest.NewTestWorld(101)
	attacker := game.PlayerID(v.OwnerID)
	// A second human with a village next door, and a queue on its lumber mill.
	defender := game.PlayerID("h2")
	gametest.NewHumanPlayer(w, defender)
	tv := gametest.AddStartVillage(w, defender, v.X+2, v.Y+2)
	tv.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
	tv.Buildings[game.BWood] = 6
	w.Player(defender).BuildQueueSlots = 3
	mustBuild(t, w, tv, game.BWood)
	mustBuild(t, w, tv, game.BWood)
	paid := tv.BuildQueue[0].Cost.Wood + tv.BuildQueue[1].Cost.Wood
	// Keep the builds queued until after the raid lands, so the damage has something to reconcile.
	for i := range tv.BuildQueue {
		tv.BuildQueue[i].CompletesAt += 10 * game.MsPerDay
	}

	w.Player(attacker).ProtectedUntil = 0
	w.Player(defender).ProtectedUntil = 0
	v.Units[game.UAxe], v.Units[game.UCatapult] = 300, 400
	b, _ := game.ParseBuilding("wood")
	c, err := game.SendCommand(w, attacker, v.ID, tv.X, tv.Y,
		game.UnitCounts{game.UAxe: 300, game.UCatapult: 400}, "attack", game.SendOpts{CatapultTarget: &b})
	if err != nil {
		t.Fatal(err)
	}
	advance(t, w, c.ArrivesAt)

	reps := w.ReportsOf(defender)
	if len(reps) == 0 {
		t.Fatal("the defender got no report")
	}
	r := reps[0]
	if r.BuildingDamage == nil || r.BuildingDamage.Building != game.BWood {
		t.Fatalf("no lumber-mill damage: %+v", r.BuildingDamage)
	}
	now := game.Resources{}
	for _, j := range tv.BuildQueue {
		now.Wood += j.Cost.Wood
	}
	if now.Wood >= paid {
		t.Fatalf("the queue was not re-priced: %v -> %v", paid, now.Wood)
	}
	if r.QueueRefund == nil || r.QueueRefund.Wood != paid-now.Wood {
		t.Fatalf("defender refund %+v, want %v", r.QueueRefund, paid-now.Wood)
	}
	// The attacker is told nothing about the defender's queue.
	for _, ar := range w.ReportsOf(attacker) {
		if ar.QueueRefund != nil {
			t.Fatalf("the attacker's report carries the defender's refund: %+v", ar.QueueRefund)
		}
	}
}

// The floor is 1 for every building, and everything a player reads has to agree with it: a report, the intel and
// the auto-farm flags must not name a level the village never reaches.
func TestTheFloorIsWhatPlayersAreTold(t *testing.T) {
	t.Run("a report names the level the village is left at", func(t *testing.T) {
		w, v := gametest.NewTestWorld(101)
		attacker := game.PlayerID(v.OwnerID)
		defender := game.PlayerID("h2")
		gametest.NewHumanPlayer(w, defender)
		tv := gametest.AddStartVillage(w, defender, v.X+2, v.Y+2)
		tv.Buildings[game.BWood] = 6
		w.Player(attacker).ProtectedUntil = 0
		w.Player(defender).ProtectedUntil = 0
		v.Units[game.UAxe], v.Units[game.UCatapult] = 300, 2000
		b, _ := game.ParseBuilding("wood")
		c, err := game.SendCommand(w, attacker, v.ID, tv.X, tv.Y,
			game.UnitCounts{game.UAxe: 300, game.UCatapult: 2000}, "attack", game.SendOpts{CatapultTarget: &b})
		if err != nil {
			t.Fatal(err)
		}
		advance(t, w, c.ArrivesAt)

		// A lumber mill has no floor: 2000 catapults take it all the way to "not built".
		if tv.Buildings[game.BWood] != game.MinLevel(game.BWood) {
			t.Fatalf("lumber mill at %d, want the floor", tv.Buildings[game.BWood])
		}
		for _, r := range w.ReportsOf(defender) {
			if r.BuildingDamage != nil && r.BuildingDamage.To != tv.Buildings[game.BWood] {
				t.Fatalf("the report says the lumber mill was left at %d, the village has %d",
					r.BuildingDamage.To, tv.Buildings[game.BWood])
			}
		}
	})

	t.Run("rams leave the wall at the floor the report names", func(t *testing.T) {
		w, v := gametest.NewTestWorld(101)
		attacker := game.PlayerID(v.OwnerID)
		defender := game.PlayerID("h2")
		gametest.NewHumanPlayer(w, defender)
		tv := gametest.AddStartVillage(w, defender, v.X+2, v.Y+2)
		tv.Buildings[game.BWall] = 20
		w.Player(attacker).ProtectedUntil = 0
		w.Player(defender).ProtectedUntil = 0
		v.Units[game.UAxe], v.Units[game.URam] = 500, 500
		c, err := game.SendCommand(w, attacker, v.ID, tv.X, tv.Y,
			game.UnitCounts{game.UAxe: 500, game.URam: 500}, "attack", game.SendOpts{})
		if err != nil {
			t.Fatal(err)
		}
		advance(t, w, c.ArrivesAt)

		if tv.Buildings[game.BWall] != game.MinLevel(game.BWall) {
			t.Fatalf("wall at %d, want the floor", tv.Buildings[game.BWall])
		}
		for _, r := range w.ReportsOf(defender) {
			if r.WallAfter != tv.Buildings[game.BWall] {
				t.Fatalf("the report says the wall was left at %d, the village has %d",
					r.WallAfter, tv.Buildings[game.BWall])
			}
		}
	})
}

// Only the town hall has a floor. Everything else can be taken to 0, which is where a village starts with most of
// them and what "not built" means, so a raid, a demolition and a conquest all have to be able to reach it.
func TestOnlyTheTownHallHasAFloor(t *testing.T) {
	if game.MinLevel(game.BMain) != 1 {
		t.Fatalf("the town hall floor is %d, want 1", game.MinLevel(game.BMain))
	}
	for _, b := range game.BuildingOrder {
		if b != game.BMain && game.MinLevel(b) != 0 {
			t.Fatalf("%s has a floor of %d, want 0", b, game.MinLevel(b))
		}
	}

	t.Run("catapults take a building to 0", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Buildings[game.BWood] = 5
		game.ApplyBuildingDamage(w, v, game.BWood, 5, 0)
		if v.Buildings[game.BWood] != 0 {
			t.Fatalf("lumber mill at %d, want 0", v.Buildings[game.BWood])
		}
	})

	t.Run("catapults stop at 1 for the town hall", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		v.Buildings[game.BMain] = 5
		game.ApplyBuildingDamage(w, v, game.BMain, 5, 0)
		if v.Buildings[game.BMain] != 1 {
			t.Fatalf("town hall at %d, want 1", v.Buildings[game.BMain])
		}
	})

	t.Run("a demolition un-builds a level-1 building but not the town hall", func(t *testing.T) {
		w, v := gametest.NewTestWorld(12345)
		me := game.PlayerID(v.OwnerID)
		v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
		v.Buildings[game.BWood], v.Buildings[game.BMain] = 1, 1
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BWood); err != nil {
			t.Fatalf("a level-1 lumber mill was not demolishable: %v", err)
		}
		if _, err := game.EnqueueDemolish(w, me, v.ID, game.BMain); err == nil {
			t.Fatal("the town hall was demolishable at level 1")
		}
	})
}

// Cancelling a build shifts the later jobs of that building down a level. That shift must not be a way around the
// town hall's floor: a demolition queued behind a build could otherwise be rewritten to aim at 0.
func TestCancellingABuildCannotShiftADemolitionBelowTheFloor(t *testing.T) {
	w, v := gametest.NewTestWorld(12345)
	me := game.PlayerID(v.OwnerID)
	v.Resources = game.Resources{Wood: 1e9, Clay: 1e9, Iron: 1e9}
	v.Buildings[game.BMain] = 1
	w.Player(me).BuildQueueSlots = 6
	build, err := game.EnqueueBuild(w, me, v.ID, game.BMain)
	if err != nil {
		t.Fatal(err)
	}
	demolish, err := game.EnqueueDemolish(w, me, v.ID, game.BMain)
	if err != nil {
		t.Fatal(err)
	}
	if demolish.TargetLevel != game.MinLevel(game.BMain) {
		t.Fatalf("the demolition aims at %d, want the floor", demolish.TargetLevel)
	}
	if _, err := game.CancelBuild(w, me, v.ID, build.ID); err != nil {
		t.Fatal(err)
	}
	for _, j := range v.BuildQueue {
		if j.TargetLevel < game.MinLevel(j.Building) {
			t.Fatalf("after the cancel a %s aims at %d, below the floor", j.Kind, j.TargetLevel)
		}
	}
	if len(v.BuildQueue) != 0 {
		t.Fatalf("the pointless demolition survived the shift: %+v", v.BuildQueue)
	}
}
