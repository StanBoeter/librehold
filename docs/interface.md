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
  in the owner's colour, slate for barbarians, a banner for a bonus).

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
- Green badges = building level (a click highlights the row in the table). A building that is not built has only a click area (a construction site while it is being built). The building table shows only buildings whose requirements are met; when resources are short, the Cost column shows the time until they are gathered.
- Right sidebar: Production (per hour), Units (troops in the village, "» recruit"), Current parameters. Between the building table and the build plan a Movements heading appears only while something is on the road. It is drawn with the same `CommandsTable` the Overview's Commands and Trading tabs use — the same four columns (type icon, route, units/loot, arrival), a countdown *and* the local clock time of the arrival, and `table-stack` turning the rows into cards on a phone; the type is an icon named by its title, as on the Overview. Each row shows the troops it carries (unit icons + counts) or the exact resources of its haul (resource icons + amounts) plus the merchant count; a haul another player is sending you has its countdown highlighted and is labelled incoming. A shipment between two of your own villages is listed on both ends — the cart goes out on the sender's panel and its arrival on the receiver's — and is not marked incoming, because it is yours. The panel holds **only this village's movements** — another of your villages' marches belongs on that village's panel — and shows at most `MOVEMENTS_PER_PAGE` (8) per page, soonest home first, with Prev/Next and a `1 / N` counter once there is more than one page. Page state is dropped when you switch village, so the counter never points into another village's list. The card is a `SidePanel` (`src/ui/components/SidePanel.tsx`) like Production, Units and Current parameters — same wooden header bar, italic title and − / + button — and that is the only one of them with no `defaultOpen`: its fold is a browser preference (`uiStore.prefs.movementsCollapsed`), so it survives the card unmounting when the last movement lands. The panel is mounted once more, at the bottom of the Market, with `scope="trade"` (see below), where the same toggle folds it.
- Build queue: each row shows the construction (a demolition is marked "Demolish: … → level N"), its progress, the time left and Cancel. Cancelling a job that is still waiting returns 100 % of what it cost, one already being worked on returns 90 %. Cancelling is refused, with a message naming the building, when it would leave another waiting job above its maximum level.

## Reports

- **Two halves, not one inbox.** The Reports view has two tabs: **Manual** (open by default) and **Auto-farm**. The
  auto-farm writes a report per raid — up to `FARM_BALANCE.autoFarmMaxPerTick` every `autoFarmIntervalMs` per village,
  which is 80 an hour from one village — so a single shared inbox was filled by a night of farming and evicted the
  reports a player actually reads, an attack that landed while they slept among them.
- **Separate budgets.** Each kind is capped on its own: `COMBAT_BALANCE.maxReports` for manual reports and
  `COMBAT_BALANCE.maxAutoFarmReports` for the auto-farm's raids (`ReportKeep` in `server/internal/game/reports.go`).
  Each pool evicts only from itself, so a flood of raids can never cost a manual report. Both stores enforce it: the
  Postgres prune in `flushRecords` (`server/internal/adapters/postgres/uow_records.go`) splits on `data->>'autoFarm'`,
  and `MemWorld.AddReport` counts each kind.
- **Bulk actions follow the tab.** "Mark all as read" and "Delete read" carry a `scope` (`all` / `manual` / `autoFarm`)
  in the `mark-all-reports-read` and `delete-read-reports` orders, so emptying one tab never touches the other. The
  older `skipAutoFarm` field is still read, so a replayed action log behaves as it did.
- **The unread counter skips the auto-farm.** `PlayerState.unreadReports` counts only manual reports, so a night of
  farming does not light the Reports tab.

## Map — village menu and sizes

- Clicking a village on the map opens a menu next to the tile (Esc closes it). Own village: resources, population, construction, troops, incoming attacks, Village/Switch/Support/Reports/More… buttons, plus collapsed Quick build and Quick recruit sections. Quick build queues the next level of an available building; Quick recruit orders units from recruitment buildings already built in that village. Both use the same client-side checks and server orders as the village screens. Foreign village: distance and march times, the latest intel (only what the player got by scouting/attacking), the last attack, the threat from that village, our commands on the way, the 3 latest reports (a click opens them) and "all →" (Reports filtered by the village), Attack/Support/Scout/Template A/More… buttons.
- Hovering a village shows a card describing it (`src/ui/map/MapHoverCard.tsx`): name, coordinates and continent (K + hundreds of y + hundreds of x), points, the player with their ranking points, bonus, the last attack with loot, troops from scouting, wall, distance; for an own village resources, Farmstead, troops and incoming attacks. It disappears while dragging the map; on touch there is none (a tap opens the menu).
- The village icon depends on points — thresholds in `server/internal/game/data_world.go` (`MapConfig.VillageSizePoints`): < 300 hut, 300 fenced settlement, 1,000 palisade, 3,000 stone wall, 9,000 stronghold with towers, 11,000 castle. Art: `src/ui/map/PixelVillage.tsx`.
- Menu data: `src/ui/map/villageInfo.ts` (a pure function, tested in `tests/map.test.ts`).
- **The map toolbar** is a bar over the map (`[data-map-display]`, the `above` slot of `TileMap`) holding the whole of
  it — where the player is looking and what is drawn there — so no page-wide strip of buttons is stranded above the
  panel and no `Map` heading is needed: the nav tab already says which view this is. Its three groups are, in order,
  the navigation (My village, zoom, `x|y` + Go), **Armies** and **Icons**. The bar spans the room the map stands in,
  not the map window, so its controls never reflow while the corner is dragged. Its height comes off the *default*
  window: the map measures the bar and shrinks, so a bar that wraps to more lines never pushes the map below the fold.
  A window the player drags out of the corner is their call and may run past the fold — the page scrolls to reach it —
  which is why the drag ceiling leaves the bar out; otherwise the default would already sit at the ceiling and the
  corner could not pull the map any taller. The gaps are tight so all three groups still fit one line at 1280 px; a
  narrower screen wraps them, and the map shrinks to match. The panel keeps only a screen-reader legend naming the
  fieldset. Because the bar is a third of a phone screen, it folds away: the switch is a bare glyph (`−`/`+`) at the
  end of the row, not a header of its own — a header would give back the space folding it saves. Folded, the bar gives
  up its panel frame and shrinks to the glyph in the top right corner: the same full-width wooden box with its
  switches pulled out would read as a broken bar, not a folded one, and would still cost the map its height. The map
  keeps its armies, its routes and its arrowheads. The choice is a local preference (`mapToolbarOpen`). It keeps two axes apart, because they
  stack: **Armies** decides which armies are drawn *at all* (their route lines and arrowheads included), while
  **Icons** only strips the sprites and markers off the armies that are drawn — with icons off, every army above keeps
  its line and arrowhead. Next to them are "Player colours" (other players' villages in their colour) and "Hide
  villages > N pts" (villages above that many points left out); the colours and the limit are per visit. A player the
  player marked by name keeps their mark colour even with "Player colours" off — see [Map — marked players](#map--marked-players).
  The army
  layers are filtered by `withArmyLayers` in `src/ui/map/armies.ts`; every toggle is on by default and remembered per
  browser in `lh-ui-prefs`:
  - "Show farming" takes the player's farm raids off the map, the armies and the command dots alike: raids sent from a
    farm template or by the auto-farm, and their way home. The server keeps this choice per player and world
    (`hide-farm-on-map`), and only the sender's state marks a command as a farm raid (`farm`).
  - "Icons" takes the army markers, the marching crowds and the command dots off the map; the villages stay (they are
    the map's content, not an army's icon), and so do the route lines and their arrows, so the map reads as terrain,
    villages and routes. With icons off the markers are not rendered at all, so their animation loop stops too.
  - "Own attacks" (`ownAttack`, `ownReturn`, `ownIntercept`) — the player's attacks and the armies coming home from them.
  - "Nearby armies" (`passingAttack`, `passingReturn`) — other players' armies passing within sight of the player's
    villages.
  - "Support" (`ownSupport`, `incomingSupport`, `passingSupport`) — support on its way, whoever sent it.
  - "Merchants" (`trade`) — the player's merchants on the road.
  An attack on the player (`incomingAttack`) and a threat to their armies (`threat`) have no toggle: no layer switch
  ever hides an attack on the player. The command dots are not a layer either — "Icons" is what takes them off.

## Map — marked players

Under the map, above the line that explains how the map works, sits the **Marked players** panel (`[data-player-marks]`,
`src/ui/map/PlayerMarksPanel.tsx`). It is the answer to "I know where they are but I cannot pick them out": type a
player's name, pick a colour, and every village of theirs is drawn in it — the roofs take the colour and the village is
ringed in it, since roofs alone are a few pixels at the default zoom — and their dots on the minimap take it too. The
minimap draws marked players' villages from the map chunks as they load, because the player's state carries only their
own villages; that is why the dots appear as the player pans the map.

- Names are matched trimmed and without regard to case, since players type them from memory; the field offers the
  players in the world as suggestions (`datalist`). A name no player has can still be marked — it is there for when
  they join or the name is corrected — but the panel says so.
- The mark outlives "Player colours": that switch turns the owners' own colours off to calm a busy map, while a mark is
  a player's deliberate choice, and would be useless exactly when the map is at its busiest.
- Marks are a display choice in `UiPrefs.mapPlayerMarks` (`src/state/uiStore.ts`), remembered per browser in
  `lh-ui-prefs` and not tied to a world, so they follow the player between worlds. The matching is `markLookup` in
  `src/ui/map/playerMarks.ts`; a new mark starts from a colour no other mark uses (`nextMarkColor`). The server knows
  nothing of them: a mark changes nothing but the drawing.

## Market

Everything trading looks like lives in `src/ui/views/MarketScreen.tsx`, and every table uses the shared
`table-game` styling (wooden header, zebra rows, `table-stack` cards on a phone).

- **Recall:** a settled shipment (a leg of an accepted offer) shows a disabled Recall, since the server refuses it
  (`settledTrade`). An ordinary market trade keeps its five-minute window.
- **World page and forms:** `PublicSettings.tradingEnabled` (always on the wire) makes the setting visible on a world's
  page before joining, as a `Trading` row with on/off plus a separate `Offer lasts (hours)` row shown while it is on.
  The admin world form has it as a live-editable checkbox (`FIELDS`), and the hosting form has it as
  "Players and bots can trade", defaulting to on.
- **Trading switched off in the world** (`WorldConfig.TradingEnabled` false): the screen looks the way the market did
  before players could trade with each other — the merchant line with the reason under it, the transfer form for your own
  villages, and the travelling trader. `Your trade offers`, `Global Market` and the merchant-shipments panel are not
  rendered, because those exist only for player-to-player deals. Moving resources between your own villages and the
  travelling trader's fixed-rate exchange are not deals with another player, so the server keeps them open; posting,
  accepting and sending to somebody else refuse with `tradingOff`, and an admin flipping the switch empties the board
  (`CloseMarket` refunds every open offer).
- **Merchant line** above the panels: "Merchants: free / total", with the capacity hint (1 merchant = 1000 resources,
  6 min/field). The market level decides the total — one per level to 11, then quadratic (level 19 = 91, level 25 = 235) — so
  this line is also the limit on how big a single trade can be. The building table's Market row shows the same number, so a
  level-up reads "91 merchants" rather than the level. The transfer form under the line (to one of your other villages,
  with **Surplus** and **Split evenly**) keeps **Send resources** pressable while the transfer is refused and raises the
  reason in the toast like Accept does, so the row of amounts and buttons never grows a sentence that a phone card would
  cut off.
- **Your trade offers** panel: only offers you posted (`myOffers` keeps `fromId === HUMAN_ID`). One table with the columns
  Offer | For | From village | Max delivery | Ratio | Expires | Action, and Withdraw as the only action — taking a deal is
  what the Global Market below is for. The second column names the posting village rather
  than repeating your own name, because the origin is what matters here: its Market supplies the merchants and the
  offer cap is per village, so identical deals from two of your villages stay on separate rows and each village
  fills its own slots. The fourth column is the **delivery limit you set when posting** ("no limit" for 0), not the
  merchant trip the board shows — on a public post there is no taker yet, so the trip is unknowable and would read as a dash. Identical deals — same sender, same delivery, same amounts —
  collapse into one row with a `×N` count, exactly like the board. `For` is tinted green where your village holds enough and
  red where it does not. On the board, Accept stays pressable while a deal is refused, and pressing
  it raises the reason in the app's error toast — "Not enough merchants: 2 needed, 1 free", "Needs 2 merchants but the
  market only has 1. Upgrade the Market to get more merchants" — rather than writing it into the row. A sentence under
  the button does not fit a phone card, and on a desktop it made the row taller for every offer on screen. A grouped
  row of your own offers puts a **withdraw-count** box next to the button (label "Withdraw N"), so copies can be taken
  back a few at a time rather than all at once; with a single copy the button is a plain "Withdraw".
- **Post an offer** (collapsed under a summary): the delivery limit in hours (0 = no limit), the give and get resource
  rows, **"How many:"** copies and the submit button, which reads "Post N offers" when the count is above one. There is no
  offer type to choose: every post goes on the board, because a targeted offer would only let one named village take it.
  The form shows no count of what is left: the limit is a concurrency one — six distinct deals per village at a time
  (`TradeBalance.PublicPerVillage`) — not a daily allowance. Once this village has its quota of distinct deals out, opening
  the form raises the refusal in the error toast and the submit button stays disabled with the same reason, while a copy of
  a deal already out still posts because copies do not count.
- **Global Market** panel: everyone else's public offers, as a table with the same columns plus Available. Identical deals
  — same poster, same delivery time, same amounts — collapse into one row with `×N`, and a take-N number box next to Accept
  posts `offerIds` in a batch. Filters above the table: player search, player-or-bot, the resource it gives, the resource
  it wants, maximum delivery time, minimum ratio and the sort order; ten rows a page. Your own offers never appear here
  (`publicBoard` keeps `o.public && o.fromId !== HUMAN_ID`), which is what makes the two panels disjoint: the Global
  Market is everyone else's public posts, Your trade offers is your own.
- **Travelling trader** panel: the market's own recurring single-resource offer, unchanged.
- **Merchant shipments** (bottom of the screen, under the travelling trader): the same Movements panel the village
  screen shows, mounted with `scope="trade"` so only merchant shipments appear — an attack or a support has nothing
  to do with the market and would only be noise here. It lists what this village's merchants are carrying and what
  another player is sending to it, with route, resources, merchant count and arrival countdown. Like the village
  panel it renders nothing when there is no shipment, so the market does not grow an empty heading, and it pages at
  eight as the village panel does.

## Overview

- The Overview is a set of tabs over every village in view, or over one village group picked on the right. **Construction**, **Units**, **Recruitment**, **Resources**, **Trading**, **Commands** and **Groups**.
- **Commands** lists the troop movements of those villages: attacks, support and returns, soonest arrival first. Merchant shipments are deliberately not here; they have their own tab. Both tabs are drawn with `CommandsTable` in `src/ui/components/CommandsTable.tsx` — the same table the village Movements panel uses.
- **Trading** is the same table (`CommandsTable`) filled with the merchant shipments of those villages, soonest first, including a shipment another player is bringing to one of them and both legs of a shipment between two of your own villages. The split is by kind, so no movement appears on both tabs. Neither tab pages: the full list is what the page is for.

## Reports

- **Filters:** all, unread, attacks, scouting, conquests, support, and **market** (settled trade deals).
- **Market reports.** When a deal settles (`AcceptTradeOffers`), each human side gets **one** report for the whole deal —
  a taker who picks up ten copies of a post reads one report, not ten; its totals cover every offer. The report says who
  the other party was (with the bot tag when it was a bot), the village the reader's incoming resources are shipped from
  and how long that shipment takes (`TradeTravelMs`), what the reader gives and what they get, and how many offers
  settled. Both sides are written by `sendMarketReports` in `src/game/trade.go`; the older world-news line still fires
  alongside it.
- A market report is drawn by `MarketReportDetail` in `src/ui/views/ReportsView.tsx` rather than the battle layout: it
  has no units, luck, wall or loot to show. In the list its "Loot" column shows what the player receives.

## Map — marked players

Under the map, above the line that explains how the map works, sits the **Marked players** list (`[data-player-marks]`,
`src/ui/map/PlayerMarksPanel.tsx`). It is the answer to "I know where they are but I cannot pick them out": pick a
player's name and a colour, and every village of theirs gets a dot in that colour on the top-left corner of its tile,
and their dots on the minimap take it too. The corner dot is the load-bearing mark, not the roofs: a roof is a few
pixels at the default zoom.

- The list is bare, not a panel of its own. It stacks in two parts: the **Marked players** label, then one row of
  chips — the colour swatch in front of the name — ending in a `+` chip. The `+` opens a **Mark a player** dialog
  holding the name field, the colour and **Cancel** / **Mark**; nothing is added until **Mark**. The label stays put
  even with nothing marked, since it is what the `+` chip below it is for; then the `+` chip is all there is under it.
- The row wraps when the marks outgrow it, and the `+` wraps with them: it is the row's last chip rather than a
  sibling of the list, so it trails the last mark wherever there is room for it and only moves to the next line when
  there is not. A list nested in the row would fill the line as soon as its chips overflowed and push the `+` down
  even where there was room beside it. The `+` is a presentational item so the list stays a list of marked players.
- A name in the row is a button: clicking it asks `Remove the mark on <name>?` with **Yes** / **No** before the mark
  goes. The swatch stays a colour input, so a mark is recoloured in place.
- Names are matched trimmed and without regard to case, since players type them from memory. The dialog's field is a
  combobox (`role="combobox"`) over a listbox of the world's players, which stays shut until a letter is typed: an
  untouched field gets no list, and emptying it puts the list away again. It filters as the name is typed, offers at
  most five names (typing is what narrows it), and takes the arrow keys and Enter to pick one, Esc or a click
  elsewhere to close it; names already marked are left out, since marking one again would only recolour it. The list
  hangs under the field as a dropdown, but is fixed rather than absolute and placed from the field's measured box
  (`useSuggestionBox`), because the dialog scrolls its content and a scroll box clips anything absolute inside it —
  which left most of the list unreachable. A name no player has is refused: the dialog says so as it is typed and
  **Mark** stays off, and the submit path checks the name again so Enter cannot slip past it. That line is laid out
  whether or not it has anything to say (hidden rather than removed), so the dialog keeps one height while a name is
  typed instead of growing and shrinking as it crosses between known and unknown.
- The mark outlives "Player colours": that switch turns the owners' own colours off to calm a busy map, while a mark is
  a player's deliberate choice, and would be useless exactly when the map is at its busiest.
- The corner dot owns the corner; a command dot on the same village moves along (`TileArt` in `src/ui/map/MapArt.tsx`).
- Your own villages carry the same corner dot, and are not marks — you cannot recolour or unmark them: **yellow**
  (`OWN_VILLAGE_COLOR`) for every one of them. The village you are in is not picked out by colour, because the map
  already gives it a gold outline. They outlive "Player colours" for the same reason a mark does, and they reach the
  minimap (`data-minimap-own` there, `data-own-village` on the map). A marked player's circle keeps the corner and
  yours sits beside it (`data-mark` and `data-own-village` on the same tile).
- Marks are a display choice in `UiPrefs.mapPlayerMarks` (`src/state/uiStore.ts`), remembered per browser in
  `lh-ui-prefs` and not tied to a world, so they follow the player between worlds. The matching is `markLookup` in
  `src/ui/map/playerMarks.ts`; a new mark starts from a colour no other mark uses (`nextMarkColor`). The server knows
  nothing of them: a mark changes nothing but the drawing.
- The minimap draws marked players' villages from the map chunks as they load (`MapCache.loaded()`), because the
  player's state carries only their own villages; that is why their dots appear as the player pans the map.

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
  stay tables with horizontal scrolling — splitting them into cards gains nothing. A cell must not carry its own
  `text-align`: in card mode the label is a flex item, so a right-aligned value would push the value across while the
  label stayed put, breaking the column of labels. The label column is `min(6.5rem, 45%)` wide, so it narrows on the
  smallest phones instead of pushing a longer value onto a second line — a player name with a bot tag after it must stay
  on one line, so **put such a name and its tag in one `inline-flex` `whitespace-nowrap` element** rather than letting
  them be two flex items of the cell. For a cell of controls only, add `action-end` next to `stack-inline` — the card CSS
  gives it the full width and pushes the controls to the right edge.
- **Toasts.** The error toast (`src/ui/components/ErrorToast.tsx`) sits at the bottom right, but below `md` the tab bar
  is fixed to the same edge and covers anything near it, so there the toast moves up by the page's own bottom padding
  (`62px` plus `env(safe-area-inset-bottom)`). `max-md` is exactly where the bar exists, since `Nav` hides it from `md`
  up. A toast placed at the bare `bottom-4` is half hidden behind the bar — `tests/mobile.test.tsx` guards this.
- **Map.** The window size is computed by `mapViewport(availW, availH, zoom)` from `src/ui/map/viewport.ts` — on
  desktop it comes out at the default 15 × 13 tiles, on a phone the window shrinks to the screen width
  and the number of tiles follows from the size. The side panel and the minimap move below the map when space runs out
  (the `SIDE_COL` threshold), and the village menu slides in from the bottom instead of sticking to the tile. Dragging
  works on `pointerdown` (mouse and finger), a **two-finger pinch** changes the zoom level (`pinchZoomDelta`,
  threshold 1.3 — below that it is finger jitter), and the threshold that tells a tap from a drag is 8 px.
  The grey corner of the frame is a **resize grip** (`data-map-resize`): dragging it grows or shrinks the window
  between `MIN_W`/`MIN_H` and the room the page gives it, and the size is remembered per browser (`lh-map-window` in
  `localStorage`, `readMapWindow`/`saveMapWindow`). Once the map is dragged too wide for the side column
  (`beside`), the minimap moves under the map and is centred on the map's own width — the column under it is capped to
  the frame, so the map itself never moves. The grip only exists from the width that can hold
  the smallest window plus its minimap (`resizable`), so on a phone the map follows the screen as before.

On top of that: buttons and fields are at least 34 px with `pointer: coarse`, `overscroll-behavior-y: none` on `body`
(otherwise dragging the map down reloads the game) and `viewport-fit=cover` in `index.html`.
