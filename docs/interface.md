# Interface

The village view, the map, the art layers and the phone layout.

## Village illustration

The village illustration is a purely presentational layer: `src/ui/scene/sceneModel.ts` computes a scene model from `GameState` (building art stages, construction sites, smoke, alarm, training ground, research progress…), and `pixel/PixelVillageScene.tsx` assembles it into an 880×600 SVG from ready pixel art sprites (`src/assets/pixel/village/`, exported with `npm run assets:pixel` — see `ASSETS.md`). Layers are sorted by `z` depth; the wall is a ring in 8 px bands split into a back and a front half, so buildings inside are drawn between them. Building animations are frame strips with `steps()`, while villagers, guards and the gate are driven by a single `requestAnimationFrame` loop (`pixel/Walkers.tsx`).

- **Every building has three separate pieces of art** — not one rescaled. Level → tier is computed by `variantFor(level, maxLevel)` (`ceil(level/max·3)`), files `buildings/<id>-<tier>.png`. Preview of the whole village outside the game: `python3 scripts/pixel/compose.py` (usage in the script header).
- Modes: Settings → Interface → Village animations **full / limited / off**; `prefers-reduced-motion` ⇒ limited by default; paused when the tab is hidden. In limited mode the frame animations (mill wheel, ironworks fire, grain), the gate and the villagers stop; status markers stay (construction site, upgrade progress bar, ⏳ for the queue, alarm, smoke after a defeat).
- Constants: `SCENE_BALANCE` (`sceneModel.ts`) — cycle 1200–6000 ms, beat throttling 800 ms, clearing beats after a skip > 60 s, a limit of 30 animated elements, alarm/ruins windows.
- Sounds: `src/ui/sound.ts` (WebAudio, synthesised), turned on in Settings.
- Map: pixel art terrain drawn in chunks on a canvas (`src/ui/map/TerrainLayer.tsx`): a biome field from the game noise
  (`biomes.ts`, `terrain.ts`), Wang tiles, trees, peaks and meadow variety (`terrainPaint.ts`); the minimap from the
  same field (`minimap.ts`). Terrain does not affect gameplay. Art and export: `ASSETS.md`.
- **Villages on the map have six development stages** (points thresholds in `MAP.villageSizePoints`): hut → fenced
  settlement → palisade → stone wall → stronghold → castle; pixel art sprites in `src/ui/map/PixelVillage.tsx` (roofs
  in the owner's colour, slate for barbarians, a banner for a bonus and for the active village).

## Materials (UI chrome and fonts)

The UI chrome is our own pixel art as well: panels, panel headers, buttons, tabs, table headers, form fields, the
bottom bar, the scrollbar thumb, the page background and the `.frame-wood` frame of the map and the minimap are
9-slice pieces from `src/assets/pixel/ui/chrome/` (exported with `npm run assets:pixel-ui`). `src/ui/pixelSkin.css`
applies them, every rule scoped to `html.pixel` (set in `game.html`); the account site uses the same pieces
(`src/account/account.css`). The origin of every file is described in **`ASSETS.md`**, and `tests/assets.test.ts`
checks the fonts.

- `src/index.css` holds the base component styles under the skin, in flat colours from `@theme`; the map ground
  under the terrain is the flat `GRASS` colour (`MAP_GROUND` in `src/ui/map/MapArt.tsx`).
- Fonts (MedievalSharp and Cinzel, SIL OFL 1.1) are hosted locally (`src/assets/fonts/`), `game.html` does not query
  any CDN — the game works offline.

## Village view

- A 2.5D scene in a panel headed "Name (N points)" (the "−" button collapses the illustration; same as Settings → Interface → Village illustration). Art: pixel art from `src/assets/pixel/village/` (layout in `layout.json`), model: `src/ui/scene/sceneModel.ts`, scene assembly and animations: `src/ui/scene/pixel/`.
- The wall changes its look with the stage (1/3 and 2/3 of the maximum level): palisade (stages 1–2) → stone wall with towers (stage 3); the gate opens when a villager approaches. Buildings have three art stages by the same rule.
- Green badges = building level (a click highlights the row in the table). A building that is not built has only a click area (a construction site while it is being built).
- Right sidebar: Production (per hour), Units (troops in the village, "» recruit"), Current parameters. The building table shows only buildings whose requirements are met; when resources are short, the Cost column shows the time until they are gathered.

## Map — village menu and sizes

- Clicking a village on the map opens a menu next to the tile (Esc closes it). Own village: resources, population, construction, troops, incoming attacks, Village/Switch/Support/Reports/More… buttons, plus collapsed Quick build and Quick recruit sections. Quick build queues the next level of an available building; Quick recruit orders units from recruitment buildings already built in that village. Both use the same client-side checks and server orders as the village screens. Foreign village: distance and march times, the latest intel (only what the player got by scouting/attacking), the last attack, the threat from that village, our commands on the way, the 3 latest reports (a click opens them) and "all →" (Reports filtered by the village), Attack/Support/Scout/Template A/More… buttons.
- Hovering a village shows a card describing it (`src/ui/map/MapHoverCard.tsx`): name, coordinates and continent (K + hundreds of y + hundreds of x), points, the player with their ranking points, bonus, the last attack with loot, troops from scouting, wall, distance; for an own village resources, Farmstead, troops and incoming attacks. It disappears while dragging the map; on touch there is none (a tap opens the menu).
- The village icon depends on points — thresholds in `server/internal/game/data_world.go` (`MapConfig.VillageSizePoints`): < 300 hut, 300 fenced settlement, 1,000 palisade, 3,000 stone wall, 9,000 stronghold with towers, 11,000 castle. Art: `src/ui/map/PixelVillage.tsx`.
- Menu data: `src/ui/map/villageInfo.ts` (a pure function, tested in `tests/map.test.ts`).
- "Show farming" (on by default) takes the player's farm raids off the map, the armies and the command dots alike:
  raids sent from a farm template or by the auto-farm, and their way home. The server keeps the choice per player and
  world (`hide-farm-on-map`), and only the sender's state marks a command as a farm raid (`farm`).

## Rally Point — the battle simulator

A tab of the Rally Point (`src/ui/views/SimulatorView.tsx`), next to Send troops, Commands and Templates. It answers
"what would this fight do" without sending anything: the player types two armies and the defence they meet, and the
answer comes from `game.SimulateBattle`, which runs the same `ResolveBattle` a real attack does, so the numbers cannot
drift from a real fight.

### The fields

- **Two columns, no frames.** On a wide screen the left column is what the player describes — the armies, then the
  wall, morale, luck and catapult target under them — and the right column is the answer: the Simulate button and
  the report the run produced, so a change and its effect are read without scrolling. Below the large breakpoint
  everything is one column in that same order. Neither column is a `.panel` box: its border, background and shadow
  only put frames between the player and the numbers.
- **Armies.** One row per unit: its icon, the attacker's troops and Smithy level, then the defender's. A noble has no
  level cell (it is bought, not researched), but the column stays open. The icon column is a fixed 18 px, not
  `auto`: an `auto` column is the one that gives way when the row runs out of space, and on a 320 px phone it
  collapsed to 0 px and hid every icon. Below the `sm` breakpoint the troop fields and level selects shrink
  (`w-14`/`w-12`, `gap-x-1`) so the whole grid still fits a 320 px screen without the page scrolling sideways. **Fill in my troops** asks which side first
  ("As attacker" / "As defender") and fills that side from the village the player is looking at: its troops, its own
  Smithy levels per unit, and — on the defending side — the wall it would be defended behind. The same garrison is
  both what the village would send and what would stand in it, so the button cannot choose for the player.
- **Wall, morale, luck.** The wall is the defender's; the attacker's is ignored. Luck is the ± `COMBAT_BALANCE.luckRange`
  slider, shown as a percentage, and is clamped server-side by `ClampLuck` so a typed-in value cannot show a fight that
  cannot happen. There is no hideout field and no loot: the simulator answers the fight, not the haul, so the server
  zeroes the haul it would otherwise work out.
- **Catapult target.** Only offered when the attacker brings catapults — nothing else breaks a building — and taking the
  last catapult away clears it rather than sending it in a run that cannot use it. The control is the send screen's own
  in wording and styling (`rally.catTarget`, `BUILDING_ORDER`) but it has **no "a random building"**: a real battle
  draws the target at random, while the simulator answers one question and must name what it broke. Leaving the choice
  out would make the server take the first candidate in `BuildingOrder`, which is always the town hall, so the label
  would promise a draw over a result that never varies.
- **The target's level.** A building plus its level, and both are needed: a catapult only aims at a building it is told
  the level of, so a target named without one is skipped for the server's guess. The field is named for the building it
  belongs to ("Barracks level:") from `sim.catapultLevel`, and its maximum is that building's own (`BUILDINGS[b].maxLevel`
  — 30 for the town hall, 25 for the barracks, 10 for the hideout). Picking a building shows the level it already has
  when a report supplied the buildings, and 1 (the lowest a village can have) otherwise. The wall is the exception: it
  already has its own level field, so choosing it as the target renames that field instead of adding a second one that
  could disagree with it. With no buildings at all the server assumes an ordinary village — a town hall at
  `SimDefaultMainLevel` and the wall that was typed — and a catapult always hits the town hall.

### The answer

Drawn as a battle report: the same card, the same section bars, the same two army tables, at the same size, and by the
report's own column rule — every unit, unless the player turned on "Only units in this battle"
(`prefs.reportsCompactUnits`), which both cards then honour. Only what the simulator genuinely cannot know differs:
there is no village name, no loot and no loyalty, because a run takes nothing and changes nothing. On a phone the two army tables scroll sideways inside their own frames, and scrolling one scrolls the other so the same unit stays under the same finger — the same behaviour a report has, wired the same way. A run is a snapshot:
editing the fields afterwards does not rewrite the answer already on screen.

Scouts sent on their own are a scouting mission, not a battle, and the server resolves them by `resolveScout`'s own
rule: only the scouts kept at home stand against them, and neither luck nor the wall is read. The simulator reaches the
same rule through `ResolveBattle` and says so — the bar reads Scouting succeeded / failed, and the wall, luck and
catapult settings are not offered, because they would be fields that change nothing.

### Prefills

`useUiStore.openSimulator(prefill)` stores a one-off `SimPrefill` and switches to the Rally Point, which opens on the
Simulator tab and consumes it. A battle report fills in both armies, the reader's own Smithy levels, the wall, the luck
and morale it was fought at, and the building its catapults broke with the level that building stood at. The enemy's
levels are not filled in: a battle does not reveal what his smithy stands at, that is what scouts are for, so his
levels stay at the simulator's default of 1 and the player sets them himself. A scout report
fills in the defender, the wall and the buildings. A field report has no button: there is no village to defend, and neither has a report the reader was blinded in — whoever was wiped out cannot say what beat him, so his copy holds no enemy army and a replay would answer a battle the report never described. The map has no simulator button: the report is where the player already has the armies in front of them.

### The wire

`POST /api/v1/worlds/{wid}/simulate` is the only entry point. `checkSimInput`
(`server/internal/app/simulator.go`) refuses a negative count, an army over `MaxSimUnits`, a wall over `maxSimWall`, a
building level over `maxSimBuildingLevel`, a morale outside `0..maxSimMorale`, and a catapult target that is not a real
building — before the world is locked for a read that would be thrown away. The server keeps no state: it answers inside
a read-only view of the world, so it changes nothing.

## Phone (mobile layout)

The game works on screens from 360 px. Three mechanisms, all checked by `tests/mobile.test.tsx`:

- **Tabs.** Below 768 px the tabs at the top disappear and a bar appears at the bottom with the four main views
  (Village, Map, Rally Point, Reports) and a **More** button with the rest. The split is in `TABS` (`primary: true`) in
  `src/ui/layout/Nav.tsx`; the unread counters of hidden tabs add up on "More". The `0`–`9` shortcuts
  work unchanged. The bar respects `env(safe-area-inset-bottom)`.
- **Tables as cards.** The `table-stack` class (next to `table-game`) turns every row into a card below 700 px, and the
  column header moves in front of the value from the `data-label` attribute. A cell without `data-label` would be a
  bare number on a phone — a test checks this, so **a new column needs `data-label`** (or the `stack-inline` class
  for cells with only buttons, which stay on one line). Matrices (units × villages, losses in a report)
  stay tables with horizontal scrolling — splitting them into cards gains nothing.
- **Map.** The window size is computed by `mapViewport(availW, availH, zoom)` from `src/ui/map/viewport.ts` — on
  desktop it comes out at the default 15 × 13 tiles, on a phone the window shrinks to the screen width
  and the number of tiles follows from the size. The side panel and the minimap move below the map when space runs out
  (the `SIDE_COL` threshold), and the village menu slides in from the bottom instead of sticking to the tile. Dragging
  works on `pointerdown` (mouse and finger), a **two-finger pinch** changes the zoom level (`pinchZoomDelta`,
  threshold 1.3 — below that it is finger jitter), and the threshold that tells a tap from a drag is 8 px.

On top of that: buttons and fields are at least 34 px with `pointer: coarse`, `overscroll-behavior-y: none` on `body`
(otherwise dragging the map down reloads the game) and `viewport-fit=cover` in `index.html`.
