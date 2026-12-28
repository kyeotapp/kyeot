# Components: the list

Use this page when: you need to pick the components for a screen, or the user names one the way the app shows it.
Not for: the steps of building a tab → guide/new-screen; an action no component does → guide/no-fit.

## Reference

Users name components as the app shows them ("가로 막대", "horizontal bars"; spacing may differ). Find that name in the table and use its `type` (`hbars`).

| `type` | Name in the app | Shows |
|---|---|---|
| `heading` | 구역 제목, Section title | a section title |
| `text` | 설명 글, Text | a paragraph |
| `stat` | 큰 숫자, Big number | one big number and a comparison |
| `stats` | 작은 숫자 묶음, Small numbers | two or three small numbers in a row |
| `bars` | 세로 막대, Bars | a trend by date |
| `hbars` | 가로 막대, Horizontal bars | items compared |
| `stackbars` | 누적 막대, Stacked bars | a total and its parts per cell |
| `groupbars` | 묶음 막대, Grouped bars | values side by side per cell |
| `line` | 꺾은선, Line | one or more lines |
| `area` | 영역 그래프, Area | a filled line, for amounts |
| `spark` | 추이 숫자, Number with trend | a number with a small trend line |
| `progress` | 진행 막대, Progress | progress toward a goal |
| `gauge` | 게이지, Gauge | a value inside a range |
| `donut` | 도넛, Donut | shares of a whole |
| `treemap` | 트리맵, Treemap | shares as areas |
| `funnel` | 퍼널, Funnel | steps that shrink, with conversion |
| `scatter` | 산점도, Scatter | two values as dots |
| `heatmap` | 히트맵, Heatmap | a two-axis grid of colored cells |
| `calendar` | 잔디 달력, Calendar heatmap | a value per date, with a daily log |
| `agenda` | 일정 달력, Schedule | events and to-dos by date |
| `compare` | 비교 카드, Compare | two values and the difference |
| `countdown` | 카운트다운, Countdown | time left until a moment |
| `rank` | 순위, Ranking | a top list, largest first |
| `list` | 줄 목록, List | rows with a value on the right |
| `table` | 표, Table | rows and columns |
| `keyvalue` | 이름-값 목록, Key-value list | name and value pairs |
| `checklist` | 체크리스트, Checklist | items the user ticks |
| `timeline` | 타임라인, Timeline | events in time order |
| `status` | 상태 신호등, Status lights | a light per service |
| `connections` | 연결된 앱, Connected apps | services, their state, a button each |
| `badges` | 배지 줄, Badges | short labels in a row |
| `callout` | 알림 칸, Callout | a notice, warning, error, or success |
| `image` | 그림, Image | one picture from an https address |
| `link` | 링크 카드, Link card | a card that opens the browser |
| `search` | 검색창, Search box | a filter for the lists on the screen |
| `pick` | 고르기 칸, Pick | a switch between several targets |
| `button` | 부탁 버튼, Ask button | a button → guide/actions |
| `refresh` | 새로고침 버튼, Refresh button | a reload of the numbers → guide/refresh |
| `divider` | 구분선, Divider | a line |
| `rooms` | 방 목록, Rooms | the built-in rooms screen |
| `routines` | 루틴 목록, Routines | the built-in routines screen |
| `period` | 기간 고르기, Choose period | the costs period and its arrows |
| `budget` | 한 달 예산, Monthly budget | the user's monthly budget |
| `costs` | 비용, Costs | old; `ui.list` shows the blocks it became |
| `use` | 조립 부품, Composite part | a composite part → guide/parts |

**Cards.** A card has one component's properties, limits, an example, and what older apps do with it. Read the card before you write the block: → guide/component/hbars. The card is the truth; a rejection `reason` names a limit the card does not list.

**Options many components share.** Without options a block has the default look. Use them when the user mentions color, emphasis, or hiding.

| Option | Value |
|---|---|
| `color`, `aColor`, `bColor` | `accent`, `ok`, `warn`, `danger`, `neutral`, `blue`, `purple`, `teal`, `coral`, `green`, `yellow`, or `#RRGGBB` |
| `show…` toggles | `true` or `false`; on by default: `"showPercent": false` |
| `decimals` | an integer in the range on the card: `"decimals": 1` |
| `sort` | `input` (as given) or `value` (largest first) |
| `color` on an item | overrides the block `color`: `{ "label": "Ads", "value": 3, "color": "danger" }` |
| `tags` on an item | chips right of the name; strings or `{ "label", "color" }`: `"tags": ["Kitchen", { "label": "New", "color": "ok" }]` |

Limits for every component: text up to 2000 characters, 500 items in a list, numbers up to 1,000,000,000,000,000, 20 blocks in a sheet, 50 `entries` per cell.

## Rules

| Rule | Why |
|---|---|
| Read the card every time; do not write names or properties from memory | They change between versions, and the deck rejects what the catalog does not have |
| Leave colors at their defaults unless the user asks. When you set one, use a color name, not `#RRGGBB` | Names adapt to light and dark |
| Do not try to set fonts. The few size options → guide/design-rules | The app theme handles type; no property sets a font |
| Keep the fallbacks a card mentions, such as `say` beside `open` and `emptyText` beside `emptyTitleOnly` → guide/empty | Some properties are newer than some apps. Older apps ignore what they do not know |

## Next

| If | Read |
|---|---|
| A block that hides when empty (`hideWhenEmpty`) or needs placeholder text | → guide/empty |
| A tap that opens a screen, a sheet, or a web page (`link`) | → guide/links |
| Day, week, and month buttons, negative values, chart ticks | → guide/charts |
| A list where the user keeps notes | → guide/notes |
| The `icon` of the screen itself | → guide/icons |
| Nothing in the table does what the user wants | → guide/no-fit |
