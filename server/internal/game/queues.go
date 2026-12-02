package game

import "math"

// Build queues, with an ownership check on every order.

func init() { registerHandler("build", onBuildEvent) }

// EffectiveBuildingLevels are the levels after every queued job (build +1, demolish −1).
func EffectiveBuildingLevels(v *Village) Buildings {
	levels := v.Buildings
	for _, job := range v.BuildQueue {
		levels[job.Building] = job.TargetLevel
	}
	return levels
}

// levelBefore is a building's level after the jobs queued before index.
func levelBefore(v *Village, b BuildingID, beforeIndex int) int {
	lvl := v.Buildings[b]
	for i := 0; i < beforeIndex && i < len(v.BuildQueue); i++ {
		if v.BuildQueue[i].Building == b {
			lvl = v.BuildQueue[i].TargetLevel
		}
	}
	return lvl
}

func DemolishTimeMs(b BuildingID, level, mainLevel int, worldSpeed float64) int64 {
	return max(BuildingBalance.MinBuildTimeMs, int64(math.Round(float64(BuildTimeMs(b, level, mainLevel, worldSpeed))/2)))
}

func jobDurationMs(v *Village, job *BuildJob, index int, cfg *WorldConfig) int64 {
	mainLevel := levelBefore(v, BMain, index)
	var base int64
	if job.Kind == "demolish" {
		base = DemolishTimeMs(job.Building, job.TargetLevel+1, mainLevel, cfg.WorldSpeed)
	} else {
		base = BuildTimeMs(job.Building, job.TargetLevel, mainLevel, cfg.WorldSpeed)
	}
	return int64(math.Round(float64(base) / sideModifiers(cfg, v.OwnerID).Building))
}

// RescheduleBuildQueue recomputes the queue's timetable: a started first job keeps its times, the next ones
// start when the previous one ends.
func RescheduleBuildQueue(v *Village, now int64, cfg *WorldConfig) {
	cursor := now
	for i := range v.BuildQueue {
		job := &v.BuildQueue[i]
		if i == 0 && job.StartedAt <= now && job.CompletesAt > now {
			cursor = job.CompletesAt
			continue
		}
		job.StartedAt = max(cursor, now)
		job.CompletesAt = job.StartedAt + jobDurationMs(v, job, i, cfg)
		cursor = job.CompletesAt
	}
}

type BuildCheck struct {
	TargetLevel int
	Cost        Resources
	PopDelta    int
	DurationMs  int64
	Blockers    []Blocker
}

// CheckBuild says whether the next level of a building can be queued (no mutation).
func CheckBuild(w World, v *Village, b BuildingID) BuildCheck {
	def := &BuildingDefs[b]
	cfg := w.Config()
	levels := EffectiveBuildingLevels(v)
	targetLevel := levels[b] + 1
	cost := BuildCost(b, min(targetLevel, def.MaxLevel))
	popDelta := BuildingPopulation(b, targetLevel) - BuildingPopulation(b, targetLevel-1)
	durationMs := int64(math.Round(float64(BuildTimeMs(b, min(targetLevel, def.MaxLevel), levels[BMain], cfg.WorldSpeed)) /
		sideModifiers(cfg, v.OwnerID).Building))
	var blockers []Blocker

	if targetLevel > def.MaxLevel {
		blockers = append(blockers, Blocker{"kind": "maxLevel"})
	}
	if slots := BuildQueueSlotsFor(w, OwnerOf(w, v)); len(v.BuildQueue) >= slots {
		blockers = append(blockers, Blocker{"kind": "queueFull", "slots": slots})
	}
	if !MeetsRequirements(levels, b) {
		var missing []BuildingRequirement
		for _, r := range def.Requirements {
			if levels[r.Building] < r.Level {
				missing = append(missing, r)
			}
		}
		blockers = append(blockers, Blocker{"kind": "requirements", "missing": missing})
	}
	if !HasResources(v.Resources, cost) {
		blockers = append(blockers, Blocker{"kind": "resources", "missing": Resources{
			Wood: math.Max(0, cost.Wood-v.Resources.Wood),
			Clay: math.Max(0, cost.Clay-v.Resources.Clay),
			Iron: math.Max(0, cost.Iron-v.Resources.Iron),
		}})
	}
	free := VillageFarmCapacity(v) - PopulationUsed(w, v)
	if popDelta > 0 && popDelta > free {
		blockers = append(blockers, Blocker{"kind": "population", "needed": popDelta, "free": free})
	}
	return BuildCheck{TargetLevel: targetLevel, Cost: cost, PopDelta: popDelta, DurationMs: durationMs, Blockers: blockers}
}

func EnqueueBuild(w World, actor PlayerID, villageID string, b BuildingID) (*BuildJob, error) {
	v, err := ownsVillage(w, actor, villageID, "build")
	if err != nil {
		return nil, err
	}
	Touch(w, v)
	check := CheckBuild(w, v, b)
	if len(check.Blockers) > 0 {
		return nil, Blocked("build", check.Blockers...)
	}
	SubtractResources(&v.Resources, check.Cost)
	v.BuildQueue = append(v.BuildQueue, BuildJob{
		ID: w.NewID("b"), Building: b, TargetLevel: check.TargetLevel, Kind: "build",
		StartedAt: w.Now(), CompletesAt: w.Now(), Cost: check.Cost,
	})
	RescheduleBuildQueue(v, w.Now(), w.Config())
	ScheduleBuildHead(w, v)
	job := v.BuildQueue[len(v.BuildQueue)-1]
	return &job, nil
}

// MinLevel is the lowest level a building may reach. Only the town hall has one: a village without it has no
// centre, and the rest of the rules read its level (build times, requirements, points). Every other building can be
// taken to 0 — that is what "not built" means, and it is where a village starts with most of them, so a raid, a
// demolition and a conquest all have to be able to reach it. The balance tables already describe a level-0 farm,
// storehouse and hideout (ResourceBalance.FarmLevel0 and friends).
func MinLevel(b BuildingID) int {
	if b == BMain {
		return 1
	}
	return 0
}

func CanDemolish(w World, v *Village, b BuildingID) bool {
	// EffectiveBuildingLevels counts the queued jobs, so a second demolition already aimed at the last level
	// is refused here rather than completing at 0.
	return EffectiveBuildingLevels(v)[b] > MinLevel(b) &&
		len(v.BuildQueue) < BuildQueueSlotsFor(w, OwnerOf(w, v))
}

// EnqueueDemolish: half the build time of the level removed, no refund, frees population when done.
func EnqueueDemolish(w World, actor PlayerID, villageID string, b BuildingID) (*BuildJob, error) {
	v, err := ownsVillage(w, actor, villageID, "demolish")
	if err != nil {
		return nil, err
	}
	Touch(w, v)
	if !CanDemolish(w, v, b) {
		return nil, Rule("cannotDemolish", map[string]any{"building": b.String()})
	}
	levels := EffectiveBuildingLevels(v)
	v.BuildQueue = append(v.BuildQueue, BuildJob{
		ID: w.NewID("b"), Building: b, TargetLevel: levels[b] - 1, Kind: "demolish",
		StartedAt: w.Now(), CompletesAt: w.Now(),
	})
	RescheduleBuildQueue(v, w.Now(), w.Config())
	ScheduleBuildHead(w, v)
	job := v.BuildQueue[len(v.BuildQueue)-1]
	return &job, nil
}

// CancelBuild refunds what the job was charged — 90 % of a started job or 100 % of a waiting one — and drops a
// level from every later job of that building. The refund comes from the job's stored cost, not from its target
// level: cancelling another job of the same building shifts that target, and a raid that batters the building
// re-prices it, so pricing the refund from it would pay back more (or less) than was taken. A cancellation that
// would lift a later job past its building's maximum level is refused rather than rewriting the queue into a
// state the rules do not allow.
func CancelBuild(w World, actor PlayerID, villageID, jobID string) (Resources, error) {
	v, err := ownsVillage(w, actor, villageID, "cancel-build")
	if err != nil {
		return Resources{}, err
	}
	Touch(w, v)
	index := -1
	for i, j := range v.BuildQueue {
		if j.ID == jobID {
			index = i
		}
	}
	if index < 0 {
		return Resources{}, Rule("noJob", map[string]any{"id": jobID})
	}
	job := v.BuildQueue[index]
	started := index == 0 && job.StartedAt <= w.Now()
	delta := 1
	if job.Kind == "build" {
		delta = -1
	}
	// Refused whether or not the job has started. A demolition is the head of any queue it is in, so waiting
	// for it to be "not started" would leave the rule unenforced in every default two-slot village.
	if blocker := shiftBlocker(v, index, job.Building, delta); blocker != nil {
		return Resources{}, Blocked("cancel-build", *blocker)
	}
	var refund Resources
	if job.Kind == "build" {
		ratio := BuildingBalance.CancelRefundQueued
		if started {
			ratio = BuildingBalance.CancelRefundStarted
		}
		// A queue stored before jobs carried their cost has no price to read; its target still stands for
		// the level it was charged for, since nothing has shifted it yet.
		cost := job.Cost
		if cost == (Resources{}) {
			cost = BuildCost(job.Building, job.TargetLevel)
		}
		refund = Resources{math.Floor(cost.Wood * ratio), math.Floor(cost.Clay * ratio), math.Floor(cost.Iron * ratio)}
	}
	v.BuildQueue = append(v.BuildQueue[:index:index], v.BuildQueue[index+1:]...)
	// A shift that would take a later job below the floor has nothing left to do: the demolition it aims at
	// would no longer lower anything, so it goes the way a pointless demolition goes after a raid.
	kept := v.BuildQueue[:0]
	for i, j := range v.BuildQueue {
		if j.Building == job.Building && i >= index {
			j.TargetLevel += delta
			if j.TargetLevel < MinLevel(j.Building) {
				continue
			}
		}
		kept = append(kept, j)
	}
	v.BuildQueue = kept
	v.Resources.Wood += refund.Wood
	v.Resources.Clay += refund.Clay
	v.Resources.Iron += refund.Iron
	RescheduleBuildQueue(v, w.Now(), w.Config())
	ScheduleBuildHead(w, v)
	return refund, nil
}

// shiftBlocker reports the later job of b that dropping the job at index by delta would lift past b's maximum
// level, or nil when every job stays legal. Only a build can be lifted: a demolition lowers a target.
func shiftBlocker(v *Village, index int, b BuildingID, delta int) *Blocker {
	if delta < 0 {
		return nil
	}
	maxLevel := BuildingDefs[b].MaxLevel
	for i := index; i < len(v.BuildQueue); i++ {
		if v.BuildQueue[i].Building == b && v.BuildQueue[i].TargetLevel+delta > maxLevel {
			blocker := Blocker{"kind": "maxLevelHeld", "building": b.String(), "job": v.BuildQueue[i].ID}
			return &blocker
		}
	}
	return nil
}

// ApplyBuildingDamage sets a building to the level a raid left it at and reconciles the village's build queue with
// it. The queue holds absolute target levels, so a job queued before the damage may no longer describe what the
// building will be: a build would skip the levels it was meant to pass through, or resurrect a battered building,
// and a demolition would rebuild what was just knocked down. Builds of that building are re-priced to the level
// they now reach (and the difference refunded), and demolitions the damage has made pointless are dropped.
// It returns what was refunded.
//
// It takes the village, not an actor: damage is done to a village the caller already holds (the defender's), and a
// barbarian village has no player to own it.
func ApplyBuildingDamage(w World, v *Village, b BuildingID, from, to int) Resources {
	Touch(w, v)
	to = max(MinLevel(b), to)
	if to > from {
		to = from
	}
	v.Buildings[b] = to
	refund := reconcileBuildQueue(w, v, b)
	RecomputePoints(v)
	return refund
}

// reconcileBuildQueue walks the jobs of one building and makes them describe the building's new level. Builds keep
// their place in the queue and are re-priced; demolitions that would no longer lower anything are dropped.
func reconcileBuildQueue(w World, v *Village, b BuildingID) Resources {
	level := v.Buildings[b]
	kept := v.BuildQueue[:0]
	var refund Resources
	for _, job := range v.BuildQueue {
		if job.Building != b {
			kept = append(kept, job)
			continue
		}
		if job.Kind == "demolish" {
			// A demolition takes one level off; once the building is at the floor, or the level it aimed
			// at is already gone, there is nothing left for it to do.
			if level <= MinLevel(b) || job.TargetLevel >= level {
				continue
			}
			job.TargetLevel = level - 1
			kept = append(kept, job)
			level = job.TargetLevel
			continue
		}
		// A build always reaches the next level, so a battered building keeps the same jobs and they
		// simply mean cheaper levels. The difference is the player's, not the raider's.
		target := level + 1
		paid := job.Cost
		if paid == (Resources{}) {
			// A job stored before jobs carried their cost was charged the price of the level it aimed
			// at, so that price stands in for what it paid.
			paid = BuildCost(b, job.TargetLevel)
		}
		job.TargetLevel = target
		job.Cost = BuildCost(b, target)
		if job.Cost.Wood < paid.Wood {
			refund.Wood += paid.Wood - job.Cost.Wood
		}
		if job.Cost.Clay < paid.Clay {
			refund.Clay += paid.Clay - job.Cost.Clay
		}
		if job.Cost.Iron < paid.Iron {
			refund.Iron += paid.Iron - job.Cost.Iron
		}
		kept = append(kept, job)
		level = target
	}
	v.BuildQueue = kept
	v.Resources.Wood += refund.Wood
	v.Resources.Clay += refund.Clay
	v.Resources.Iron += refund.Iron
	RescheduleBuildQueue(v, w.Now(), w.Config())
	ScheduleBuildHead(w, v)
	return refund
}

// ScheduleBuildHead schedules `build:<village>` at the end of the first job, or cancels it for an empty queue.
func ScheduleBuildHead(w World, v *Village) {
	key := "build:" + v.ID
	if len(v.BuildQueue) > 0 {
		w.Schedule(key, v.BuildQueue[0].CompletesAt)
	} else {
		w.Unschedule(key)
	}
}

// planFeeder sends the next build plan step to the queue (set by plan.go).
var planFeeder func(w World, villageID string)

// onBuildEvent finishes the first job if its time has come.
func onBuildEvent(w World, villageID string) error {
	v := w.Village(villageID)
	if v == nil || len(v.BuildQueue) == 0 {
		return nil
	}
	job := v.BuildQueue[0]
	if job.CompletesAt > w.Now() {
		ScheduleBuildHead(w, v)
		return nil
	}
	// Production up to the completion counts at the old level.
	Touch(w, v)
	v.Buildings[job.Building] = job.TargetLevel
	v.BuildQueue = append([]BuildJob{}, v.BuildQueue[1:]...)
	RecomputePoints(v)
	if id, h := humanOf(w, v); h != nil {
		SamplePoints(w, id)
	}
	RescheduleBuildQueue(v, w.Now(), w.Config())
	ScheduleBuildHead(w, v)
	if len(v.BuildPlan) > 0 && planFeeder != nil {
		planFeeder(w, villageID)
	}
	return nil
}
