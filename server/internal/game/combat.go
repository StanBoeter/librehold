package game

import (
	"math"
	"sort"
)

// Battle resolution. ResolveBattle is pure: all randomness comes in through Luck and Rng.

type BattleSide struct {
	Units    UnitCounts `json:"units"`
	Research UnitCounts `json:"research"` // research levels 0–3
}

type BattleDefender struct {
	BattleSide
	Wall      int       `json:"wall"`
	Buildings Buildings `json:"buildings"`
	Resources Resources `json:"resources"`
	HideLevel int       `json:"hideLevel"`
}

type BattleInput struct {
	Attacker       BattleSide     `json:"attacker"`
	Defender       BattleDefender `json:"defender"`
	Luck           float64        `json:"luck"` // in [-0.25, 0.25]
	Morale         float64        `json:"morale"`
	CatapultTarget *BuildingID    `json:"catapultTarget,omitempty"`
	Rng            func() float64 `json:"-"` // random catapult target (deterministic per command)
	LossMode       BattleLossMode `json:"lossMode"`
	// Field marks a meeting on the road rather than an attack on a village: both sides use their attack power,
	// with no wall or village base defence.
	Field bool `json:"field,omitempty"`
}

type BattleResult struct {
	Kind              string          `json:"kind"`    // battle | scout
	Outcome           string          `json:"outcome"` // attackerWon | defenderWon
	AttackPower       float64         `json:"attackPower"`
	DefensePower      float64         `json:"defensePower"`
	Luck              float64         `json:"luck"`
	Morale            float64         `json:"morale"`
	AttackerLosses    UnitCounts      `json:"attackerLosses"`
	AttackerSurvivors UnitCounts      `json:"attackerSurvivors"`
	DefenderLosses    UnitCounts      `json:"defenderLosses"`
	DefenderSurvivors UnitCounts      `json:"defenderSurvivors"`
	WallBefore        int             `json:"wallBefore"`
	WallAfter         int             `json:"wallAfter"`
	BuildingDamage    *BuildingDamage `json:"buildingDamage,omitempty"`
	// QueueRefund is set by ResolveAttackArrival when the damage reconciled the defender's build queue. The
	// battle itself cannot know it: only the village holds the queue.
	QueueRefund  *Resources `json:"queueRefund,omitempty"`
	Haul         Resources  `json:"haul"`
	HaulCapacity float64    `json:"haulCapacity"`
	// Scouts is the scouts' own fight inside a larger army, resolved as if they had been sent alone.
	Scouts *ScoutResult `json:"scouts,omitempty"`
}

// ScoutResult is the scouts' part of a mixed army: their fight against the defending scouts, exactly as if they had
// been sent by themselves.
type ScoutResult struct {
	Outcome   string     `json:"outcome"`
	Losses    UnitCounts `json:"losses"`
	Survivors UnitCounts `json:"survivors"`
}

func IsScoutMission(u UnitCounts) bool {
	n := u.Total()
	return n > 0 && u[UScout] == n
}

func researchFactor(research UnitCounts, u UnitID) float64 {
	return 1 + ResearchBonus(research[u])
}

// DistributeLosses spreads losses in proportion to numbers: floors first, the remainder from the largest
// unit type, so the losses sum to round(total × ratio).
func DistributeLosses(units UnitCounts, ratio float64) (losses, survivors UnitCounts) {
	r := math.Max(0, math.Min(1, ratio))
	target := int(math.Round(float64(units.Total()) * r))
	assigned := 0
	var present []UnitID
	for _, u := range UnitIDs {
		if units[u] > 0 {
			present = append(present, u)
		}
	}
	for _, u := range present {
		l := int(math.Floor(float64(units[u]) * r))
		losses[u] = l
		assigned += l
	}
	order := append([]UnitID(nil), present...)
	sort.SliceStable(order, func(i, j int) bool { return units[order[i]] > units[order[j]] })
	remainder := target - assigned
	for guard := 0; remainder > 0 && guard < 100_000; guard++ {
		progressed := false
		for _, u := range order {
			if remainder <= 0 {
				break
			}
			if losses[u] < units[u] {
				losses[u]++
				remainder--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	for _, u := range present {
		survivors[u] = units[u] - losses[u]
	}
	return losses, survivors
}

func WallHp(level int) float64 {
	return CombatBalance.WallHpA*math.Pow(float64(level), 1.5) + CombatBalance.WallHpB
}

func BuildingHp(level int) float64 {
	return CombatBalance.BuildingHpA*math.Pow(float64(level), 1.5) + CombatBalance.BuildingHpB
}

// BatterLevels takes levels off from the top while the power lasts.
func BatterLevels(level int, power float64, hp func(int) float64, minLevel int) int {
	l, p := level, power
	for l > minLevel {
		cost := hp(l)
		if p < cost {
			break
		}
		p -= cost
		l--
	}
	return l
}

// ComputeHaul takes loot in proportion to the resources above the hiding place, up to capacity, in integers.
func ComputeHaul(capacity float64, resources Resources, hideLevel int) Resources {
	hide := HideCapacity(hideLevel)
	var avail Resources
	for _, r := range ResourceIDs {
		avail.Set(r, math.Max(0, math.Floor(resources.Get(r))-hide))
	}
	total := SumResources(avail)
	c := math.Max(0, math.Floor(capacity))
	var haul Resources
	if total == 0 || c == 0 {
		return haul
	}
	if total <= c {
		return avail
	}
	taken := 0.0
	for _, r := range ResourceIDs {
		h := math.Floor((c * avail.Get(r)) / total)
		haul.Set(r, h)
		taken += h
	}
	// The rounding remainder goes where something is still left.
	rest := c - taken
	for guard := 0; rest > 0 && guard < 10; guard++ {
		for _, r := range ResourceIDs {
			if rest <= 0 {
				break
			}
			if haul.Get(r) < avail.Get(r) {
				haul.Set(r, haul.Get(r)+1)
				rest--
			}
		}
	}
	return haul
}

type attackPower struct{ total, infantry, cavalry, archer float64 }

func attackPowerOf(side BattleSide) attackPower {
	var ap attackPower
	for _, u := range UnitIDs {
		n := side.Units[u]
		if n <= 0 {
			continue
		}
		p := float64(n) * UnitDefs[u].Attack * researchFactor(side.Research, u)
		switch UnitDefs[u].AttackClass {
		case ClassCavalry:
			ap.cavalry += p
		case ClassArcher:
			ap.archer += p
		default:
			ap.infantry += p
		}
	}
	ap.total = ap.infantry + ap.cavalry + ap.archer
	return ap
}

func defensePowerOf(side BattleSide) (general, cavalry, archer float64) {
	for _, u := range UnitIDs {
		n := side.Units[u]
		if n <= 0 {
			continue
		}
		b := researchFactor(side.Research, u)
		general += float64(n) * UnitDefs[u].Defense * b
		cavalry += float64(n) * UnitDefs[u].DefenseCavalry * b
		archer += float64(n) * UnitDefs[u].DefenseArcher * b
	}
	return
}

func resolveScout(in BattleInput) BattleResult {
	att := float64(in.Attacker.Units[UScout])
	def := float64(in.Defender.Units[UScout]) * CombatBalance.ScoutDefenseFactor
	outcome, losses, survivors := scoutFight(in.Attacker.Units, in.Defender.Units)
	return BattleResult{
		Kind: "scout", Outcome: outcome, AttackPower: att, DefensePower: def, Morale: in.Morale,
		AttackerLosses: losses, AttackerSurvivors: survivors,
		DefenderSurvivors: in.Defender.Units, WallBefore: in.Defender.Wall, WallAfter: in.Defender.Wall,
	}
}

// scoutFight is a scouting run on its own: the scouts meet only the defending scouts, each of which counts
// ScoutDefenseFactor times. If they are stronger they get through, losing some; otherwise every scout dies. The
// defender loses nothing either way.
func scoutFight(scouts, defenders UnitCounts) (outcome string, losses, survivors UnitCounts) {
	att := float64(scouts[UScout])
	def := float64(defenders[UScout]) * CombatBalance.ScoutDefenseFactor
	if att > def {
		ratio := 0.0
		if def > 0 {
			ratio = math.Pow(def/att, CombatBalance.LossExponent)
		}
		losses, survivors = DistributeLosses(scouts, ratio)
		return "attackerWon", losses, survivors
	}
	return "defenderWon", scouts, UnitCounts{}
}

// ResolveBattle fights an army against a village, or another army in the field when in.Field is set. Scouts are
// always handled as scouts, even in a mixed army: they fight the defending scouts on their own, exactly as if they
// had been sent by themselves, and the rest of the army fights as if they were not there. They are the only unit
// whose losses do not depend on the rest of the army.
func ResolveBattle(in BattleInput) BattleResult {
	if IsScoutMission(in.Attacker.Units) {
		return resolveScout(in)
	}
	scouts := in.Attacker.Units[UScout]
	if scouts == 0 {
		return resolveArmy(in)
	}
	outcome, scoutLosses, scoutSurvivors := scoutFight(UnitCounts{UScout: scouts}, in.Defender.Units)
	in.Attacker.Units[UScout] = 0
	res := resolveArmy(in)
	res.Scouts = &ScoutResult{Outcome: outcome, Losses: scoutLosses, Survivors: scoutSurvivors}
	res.AttackerLosses[UScout], res.AttackerSurvivors[UScout] = scoutLosses[UScout], scoutSurvivors[UScout]
	return res
}

// resolveArmy fights the army without the scouts of a mixed army, which fought their own fight already. The defending
// scouts are not a separate side: they stand in the wall's garrison like every other unit, so the army's losses fall
// on them as they do on the spearmen beside them.
func resolveArmy(in BattleInput) BattleResult {
	ap := attackPowerOf(in.Attacker)
	attackEff := ap.total * (1 + in.Luck) * in.Morale
	shareInf, shareCav, shareArch := 1.0, 0.0, 0.0
	if ap.total > 0 {
		shareInf, shareCav, shareArch = ap.infantry/ap.total, ap.cavalry/ap.total, ap.archer/ap.total
	}
	wall := in.Defender.Wall
	var defenseEff float64
	if in.Field {
		defenseEff = attackPowerOf(in.Defender.BattleSide).total
	} else {
		general, cavalry, archer := defensePowerOf(in.Defender.BattleSide)
		weighted := general*shareInf + cavalry*shareCav + archer*shareArch
		villageBase := CombatBalance.VillageBaseDefense + CombatBalance.VillageDefensePerWall*float64(wall)
		defenseEff = (weighted + villageBase) * math.Pow(CombatBalance.WallDefenseFactor, float64(wall))
	}

	reduced := 1.0
	if in.LossMode == "reduced" {
		reduced = CombatBalance.ReducedLossFactor
	}
	res := BattleResult{Kind: "battle", AttackPower: attackEff, DefensePower: defenseEff, Luck: in.Luck,
		Morale: in.Morale, WallBefore: wall, WallAfter: wall}
	if attackEff > defenseEff {
		res.Outcome = "attackerWon"
		ratio := math.Pow(defenseEff/attackEff, CombatBalance.LossExponent) * reduced
		res.AttackerLosses, res.AttackerSurvivors = DistributeLosses(in.Attacker.Units, ratio)
		res.DefenderLosses = in.Defender.Units
	} else {
		res.Outcome = "defenderWon"
		ratio := 0.0
		if defenseEff > 0 {
			ratio = math.Pow(attackEff/defenseEff, CombatBalance.LossExponent) * reduced
		}
		res.DefenderLosses, res.DefenderSurvivors = DistributeLosses(in.Defender.Units, ratio)
		res.AttackerLosses = in.Attacker.Units
	}

	if res.Outcome == "attackerWon" {
		if rams := res.AttackerSurvivors[URam]; rams > 0 && wall > 0 {
			power := float64(rams) * researchFactor(in.Attacker.Research, URam) * (1 + in.Luck)
			res.WallAfter = BatterLevels(wall, power, WallHp, MinLevel(BWall))
		}
		if cats := res.AttackerSurvivors[UCatapult]; cats > 0 {
			minOf := func(b BuildingID) int {
				if b == BMain {
					return 1
				}
				return 0
			}
			var target *BuildingID
			if in.CatapultTarget != nil && in.Defender.Buildings[*in.CatapultTarget] > minOf(*in.CatapultTarget) {
				target = in.CatapultTarget
			} else {
				var candidates []BuildingID
				for _, b := range BuildingOrder {
					if in.Defender.Buildings[b] > minOf(b) {
						candidates = append(candidates, b)
					}
				}
				if len(candidates) > 0 {
					t := candidates[int(math.Floor(in.Rng()*float64(len(candidates))))%len(candidates)]
					target = &t
				}
			}
			if target != nil {
				from := in.Defender.Buildings[*target]
				power := float64(cats) * researchFactor(in.Attacker.Research, UCatapult) * (1 + in.Luck) * CombatBalance.CatapultFactor
				// The floor is applied here, not where the damage is written, so the report, the intel
				// and the auto-farm flags all name the level the village is actually left at.
				if to := max(MinLevel(*target), BatterLevels(from, power, BuildingHp, minOf(*target))); to != from {
					res.BuildingDamage = &BuildingDamage{Building: *target, From: from, To: to}
				}
			}
		}
		for _, u := range UnitIDs {
			res.HaulCapacity += float64(res.AttackerSurvivors[u]) * UnitDefs[u].Haul
		}
		res.Haul = ComputeHaul(res.HaulCapacity, in.Defender.Resources, in.Defender.HideLevel)
	}
	return res
}
