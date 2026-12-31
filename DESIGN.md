---
name: Auto-scaling lab
description: A midnight-enamel expo pass where every real request rides an ink line from nginx into the instance that served it.
colors:
  ground: "#0f1f3d"
  steel: "#172b52"
  porcelain: "#f4f1e8"
  muted: "#c9c4b3"
  rule: "rgb(244 241 232 / 0.16)"
  rule-strong: "rgb(244 241 232 / 0.3)"
  red: "#e03a3e"
  red-text: "#ff8a8a"
  ink-1: "#2f6fd6"
  ink-2: "#f2b134"
  ink-3: "#2e9b5d"
  ink-4: "#b06bd6"
  ink-5: "#4fc3c7"
typography:
  display:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "96px"
    fontWeight: 700
    lineHeight: 0.86
    letterSpacing: "-0.02em"
  readout:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "54px"
    fontWeight: 700
    lineHeight: 1
  readout-sm:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "40px"
    fontWeight: 700
    lineHeight: 1
  figure:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "32px"
    fontWeight: 600
    lineHeight: 1.1
  headline:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "26px"
    fontWeight: 700
    lineHeight: 1
  plate:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "26px"
    fontWeight: 700
    lineHeight: 1
    letterSpacing: "0.03em"
  rail-figure:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "24px"
    fontWeight: 600
    lineHeight: 1.1
  title:
    fontFamily: "Barlow Condensed, Arial Narrow, sans-serif"
    fontSize: "20px"
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: "0.01em"
  body:
    fontFamily: "Barlow, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 400
    lineHeight: 1.4
    fontFeature: "tnum"
  label:
    fontFamily: "Barlow, system-ui, sans-serif"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.4
  button:
    fontFamily: "Barlow, system-ui, sans-serif"
    fontSize: "16px"
    fontWeight: 600
  mono:
    fontFamily: "IBM Plex Mono, ui-monospace, monospace"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.65
  mono-label:
    fontFamily: "IBM Plex Mono, ui-monospace, monospace"
    fontSize: "15px"
    fontWeight: 500
rounded:
  none: "0px"
  round: "50%"
spacing:
  hairline: "3px"
  xs: "8px"
  sm: "12px"
  md: "16px"
  lg: "24px"
  xl: "28px"
  station-x: "32px"
  page-x: "40px"
  gutter: "72px"
  terminus: "10px"
components:
  button-primary:
    backgroundColor: "{colors.porcelain}"
    textColor: "{colors.ground}"
    typography: "{typography.button}"
    rounded: "{rounded.none}"
    padding: "0 16px"
    height: "44px"
  button-secondary:
    backgroundColor: "transparent"
    textColor: "{colors.porcelain}"
    typography: "{typography.button}"
    rounded: "{rounded.none}"
    padding: "0 16px"
    height: "44px"
  input-number:
    backgroundColor: "transparent"
    textColor: "{colors.porcelain}"
    rounded: "{rounded.none}"
    padding: "6px 10px"
    height: "44px"
  status-plate:
    backgroundColor: "{colors.porcelain}"
    textColor: "{colors.ground}"
    typography: "{typography.plate}"
    rounded: "{rounded.none}"
    padding: "14px 20px"
    width: "172px"
  rail-stamp:
    backgroundColor: "{colors.red}"
    textColor: "{colors.porcelain}"
    rounded: "{rounded.none}"
    padding: "3px 8px"
  request-dot:
    backgroundColor: "{colors.porcelain}"
    rounded: "{rounded.round}"
    size: "12px"
  request-dot-rejected:
    backgroundColor: "{colors.red}"
    rounded: "{rounded.round}"
    size: "12px"
  log-entry-newest:
    backgroundColor: "{colors.steel}"
    textColor: "{colors.porcelain}"
    typography: "{typography.mono}"
    padding: "0 8px"
---

# Design System: Auto-scaling lab

## Overview

**Creative North Star: "The Midnight Expo Pass"**

The pool is a kitchen expo pass drawn in midnight enamel. Each instance is one horizontal rail of 20 porcelain slots, one slot per request it served in the last 60 seconds. A porcelain terminus bar on the left edge stands for nginx, and one coloured ink line per instance runs from it, behind the slots, to the rail's end. Real responses travel those lines as dots. When the rails fill, another rail opens below them.

Structure comes from rails, hairline rules and numbers, never from boxed cards. The page is dark and flat: a ground of deep navy, one raised steel band for the pass and the newest log line, porcelain for type and filled slots. Counts are large condensed figures with tabular numerals. The log is monospace ticket tape. Motion is short and stepped, and every moving thing is caused by a real event from the running stack.

The dark palette is a deliberate departure from the workspace brief rule "Light background, dark text, one accent colour" (`documentation/briefs/README.md`). Darshan chose Midnight enamel in this redesign. The earlier light look is retired and is not part of this system.

**Key Characteristics:**
- Midnight ground, raised steel, porcelain type; colour beyond that is either an instance's ink or red for overload.
- One ink per instance, assigned by instance number, carried by its line, its stop ring and the top edge of its filled slots.
- Rails, rules and figures carry the layout; no cards, no shadows, no rounded panels.
- Condensed poster figures for counts, Barlow for words, IBM Plex Mono for the log and machine names.
- Stepped changes of 300 ms in three 100 ms steps for the Active instances count, the status plate and slot fills; eased travel only for request dots and line draws.

## Colors

A midnight enamel board: two navies, one porcelain, five instance inks, one alarm red.

### Primary
- **Porcelain** (porcelain): all primary type, filled slots, the terminus bar, the status plate fill, the primary button fill, request dots and the focus outline.

### Secondary
- **Instance Inks** (ink-1 to ink-5: transit blue, amber, signal green, violet, harbour teal): one per instance, chosen by the instance number's position modulo 5, so app-1 is blue and app-6 is blue again. An ink appears only on its own rail: the 6 px line, the 12 px stop ring before the name, the 5 px top edge of each filled slot, and the ring around that rail's dots.

### Tertiary
- **Alarm Red** (red): overload only. The top edge of filled slots on a rail at or above 80 % utilization, that rail's Utilization figure, the Turned away (429) count once it is above zero, the per-rail `429 ×N` stamp fill, and rejected request dots.
- **Readable Red** (red-text): red at small sizes only: 15 px field error text, the invalid-input border, and the status badge of a rail that is not running (unreachable). It exists because Alarm Red is too dark to read at 15 px on the ground.

### Neutral
- **Midnight Ground** (ground): page background; also the text colour on porcelain fills.
- **Raised Steel** (steel): the pass band across the top, the newest log line, and the sticky traffic bar on narrow screens.
- **Muted Porcelain** (muted): labels, the "of N max" suffix, status badges, container IDs, older log lines, button and input borders, and the dashed line of an unreachable rail.
- **Rule** (rule): every 1 px hairline: under the pass, between rails, between stations.
- **Strong Rule** (rule-strong): the dashed outline of an empty slot, the dashed top edge of the log, and the scrollbar thumb.

### Named Rules
**The Red Means Overload Rule.** Red marks a full rail, a rejected request or a 429 count, and nothing else. Readable Red covers the same meaning at small sizes, plus field errors and the unreachable badge.

**The Own Ink Rule.** An instance's ink never appears outside its own rail. Inks are not chart colours or accents for other components.

## Typography

**Display Font:** Barlow Condensed 600/700 (with Arial Narrow)
**Body Font:** Barlow 400/600 (with system-ui)
**Label/Mono Font:** IBM Plex Mono 400/500 (with ui-monospace)

**Character:** Condensed transit-board figures over a plain humanist sans, with a typewriter mono for the log. All faces are self-hosted latin-subset woff2 files in `viz/fonts/`, and the 700 condensed face is preloaded.

### Hierarchy
- **Display** (700, 96 px, 0.86): the Active instances count only; 64 px under 760 px.
- **Readout** (700, 54 px, 1): the Requests per second readout; 32 px under 760 px.
- **Readout Small** (700, 40 px, 1): the Turned away (429) count; 32 px under 760 px.
- **Figure** (600, 32 px, 1.1): the four smaller figures in the pass; 28 px under 760 px, the workspace floor for key numbers.
- **Headline** (700, 26 px, 1): rail names and the Instances heading; rail names drop to 22 px under 760 px.
- **Plate** (700, 26 px, uppercase, 0.03em): the Scaling status plate only; 20 px under 760 px.
- **Rail Figure** (600, 24 px, 1.1): Requests (60s), Capacity and the Utilization percentage on each rail; 20 px under 760 px.
- **Title** (700, 20 px, 1.2): station and log headings, and the page title at 22 px.
- **Body** (400, 16 px, 1.4): default text, with tabular numerals set on the body.
- **Label** (400, 15 px): every label, legend, badge and field error. 15 px is the smallest label; only the 14 px mono (log, container IDs) is smaller, and nothing goes below the workspace floor of 14 px.
- **Mono** (400, 14 px, 1.65): the event log and container IDs. **Mono Label** (500, 15 px) names the nginx terminus.

### Named Rules
**The Tabular Figures Rule.** Every number uses tabular numerals so counts do not shift width as they change.

**The Condensed Counts Rule.** Counts are set in Barlow Condensed. Words are set in Barlow. Machine output is set in IBM Plex Mono.

## Layout

The page has three parts. The pass is a full-width steel band in a 4-column grid (title, Serving now, the four figures, the status plate) with 24 px by 40 px padding. Below it, the floor is a two-column grid: the pool and the event log on the left, and a 380 px station column on the right with Load generator above Pool limits. A 1 px rule divides the two columns.

Inside the pool, every rail shares a 72 px gutter on the left. The 10 px porcelain terminus bar sits at the left edge of each rail, the ink line starts at the terminus, and the 20 slots start after the gutter. Rail figures sit in a 210 px column on the right of each rail. Slots are packed edge to edge with a 3 px gap, 44 px tall.

Spacing steps: 8, 12, 16, 24, 28, 32, 40 px. Page sides are 40 px, stations 32 px, sections start 28 px from their top rule.

At 1100 px or less, the floor becomes one column in the order pool, traffic, configuration, log, and the traffic station sticks to the bottom of the viewport on a steel ground. At 760 px or less, the gutter shrinks to 28 px and the terminus to 8 px. The pass turns into two columns with the figures in a 2-by-2 grid. Each rail stacks its head, slots and figures, and the slots shrink to 34 px tall with a 2 px gap while staying in one row of 20. The traffic bar puts its three buttons in one row. One column works at 390 px.

## Elevation & Depth

The system is flat. It has no shadows. Depth comes from two tones: steel lifts the pass, the newest log line and the narrow-screen traffic bar off the ground. Hairline rules separate everything else. Reversal does the rest: porcelain fills on the status plate, the primary button and filled slots read as the top layer.

### Named Rules
**The Flat Enamel Rule.** Nothing casts a shadow and nothing floats. A surface is either ground or steel, and a mark is either porcelain, ink or red.

## Shapes

Every rectangle has square corners: plate, buttons, inputs, slots, stamp and the log band. The only round shapes are on the rails: the 12 px stop ring before each rail name and the 12 px request dots. Borders are 1 px rules for structure, 1.5 px muted borders for controls, dashed lines for empty or missing things (empty slots, the log's top edge, an unreachable rail's line), and a 6 px solid ink line for each instance.

## Components

### Buttons
Plain and square, with porcelain or muted strokes.
- **Shape:** square corners, at least 44 px tall, 16 px side padding, Barlow 600 16 px.
- **Primary (Add 5 req/s):** porcelain fill with ground text. On hover the fill goes to white. It spans both columns of the button grid on desktop.
- **Secondary (Drop 5 req/s, Stop sending, Save limits):** transparent fill, porcelain text, 1.5 px muted border. On hover the fill becomes porcelain at 10 %.
- **Active:** the button moves down 1 px. **Disabled:** opacity 0.4. **Focus:** a 2 px porcelain outline offset 3 px, the same on every control.

### Inputs / Fields
- **Style:** number fields with transparent fill, 1.5 px muted border, square corners, 44 px tall, porcelain Barlow Condensed 600 24 px. The Requests per second slider takes porcelain as its accent colour.
- **Error:** the border turns Readable Red, and a 15 px Readable Red message appears under the field. The error element is hidden while empty.

### Status Plate
The one reversed block in the pass: porcelain fill, ground text, Plate type, at least 172 px wide, centered text. It is always reversed. Only its text changes (Steady, Scaling out, At max, Low load, Scaling in), and each change snaps in over 300 ms in three 100 ms steps.

### Rail (instance)
The signature component. It is a row between two hairlines, not a card.
- **Head:** the stop ring in the rail's ink, the instance name in Headline type, the status badge in muted 15 px, the container ID in mono pushed to the right (hidden at 760 px or less, where the stamp takes its place), and the `429 ×N` stamp.
- **Track:** the porcelain terminus bar, the 6 px ink line from the terminus to the rail's end, and the 20 slots in front of it. An empty slot has a 1 px dashed Strong Rule outline. A slot fills or empties over 300 ms in three steps. A filled slot is porcelain with a 5 px top edge in the rail's ink, or in Alarm Red when the rail is at or above 80 % utilization.
- **Figures:** Requests (60s) and Capacity in Rail Figure type, then "Utilization N%" with the percentage in porcelain, or Alarm Red at 80 % or more.
- **Unreachable:** the ink line becomes a dashed muted line, the stop ring turns muted, the badge turns Readable Red, and the slots fade to 0.45 opacity.
- **Opening:** the line draws outward from the terminus in 300 ms, and the head, slots and figures appear after it. The name gets a 3 px porcelain underline for 3 s. **Closing:** the line retracts in 300 ms and the row is removed after 320 ms.

### Rejection Stamp
A square Alarm Red block with porcelain Barlow Condensed 700 20 px text, `429 ×N`, in the rail head. N is the number of real 429 responses from that instance in the last 60 s. The stamp is hidden at zero and is hidden from screen readers, because the slots' label carries the same count.

### Request Dot
A 12 px porcelain circle with a 2 px ring in the rail's ink. It appears only for a real response that names its instance. A 200 dot travels the line in 450 ms and lands on the slot it filled. A 429 dot is solid Alarm Red, takes 380 ms and stops just before the first slot. Each dot fades out in two 90 ms steps. At most 40 dots are on screen at once.

### Event Log (ticket tape)
IBM Plex Mono 14 px on the ground below a 2 px dashed top edge. The newest line is first and sits on a steel band in porcelain. Lines that name a cause (DETECTED) are porcelain 500, lines that report a scale action are porcelain, and all other lines are muted. The log keeps 300 lines, scrolls inside a fixed height, and can take keyboard focus.

## Do's and Don'ts

### Do:
- **Do** build structure from rails, 1 px rules and figures on the ground and steel bands.
- **Do** give each instance its own ink, assigned by instance number from the five inks in order, and use it only on that instance's rail.
- **Do** set every count in Barlow Condensed with tabular numerals, and keep labels at 15 px or larger in Muted Porcelain.
- **Do** use Alarm Red for full rails, rejected dots, the stamp and the 429 count, and Readable Red for red text at 15 px.
- **Do** step state changes over 300 ms in three 100 ms steps (the workspace rule asks for 300 to 600 ms), and keep eased motion for dots and line draws. Under `prefers-reduced-motion`, show no dots and no line draws, and apply changes instantly.
- **Do** drive every dot, slot and rail change from a real response or a real SSE event.

### Don't:
- **Don't** put instances, figures or controls in boxed cards with rounded corners.
- **Don't** add shadows, glows or gradients to make something look raised; use steel instead.
- **Don't** use an instance ink for anything other than its rail, or use red for decoration or for any state other than overload and errors.
- **Don't** animate a scale event that the autoscaler did not report, or add dots that do not come from a response.
- **Don't** fall back to the KPI tile row over a card grid and a line chart.
- **Don't** load fonts or assets from a CDN; fonts are self-hosted in `viz/fonts/`.
