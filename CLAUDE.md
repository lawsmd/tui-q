# tui-q

A mouse-driven terminal UI for working ticket queues, built on the Charm stack
(Bubble Tea, Lip Gloss, Bubbles, huh, glamour). The command is `tq`.

This repository is the generic core. It supports ticketing platforms (Jira, Azure
DevOps) and tickets of its own, kept in files in a project folder (local tickets). It
knows nothing about any organisation that uses one.

## Naming rule

Nothing in this repository may name an employer, a client, a site hostname, a project
key, a custom field ID, a workflow belonging to one organisation, or a person. That covers
code, comments, tests, fixtures, docs, commit messages, and branch names.

- "Run this code for Jira and that code for Azure DevOps" belongs here.
- How one organisation has set up its Jira or Azure DevOps belongs in that organisation's
  instance module.
- Fixtures use invented data: `DEMO-101`, `example.com`, `field_42`.

`scripts/check-names` enforces the rule from the git hooks against a denylist kept outside
the repository. If a hook refuses a commit, move the specifics out. Do not weaken the
hook, skip it, or edit the denylist to get a commit through.

## Where a change goes

| Request | Destination |
|---|---|
| A feature for every tui-q instance | this repository |
| Names, queries, field IDs, colours, layout choices | the instance's `profile.toml` |
| Behaviour or look wanted by one instance only | Go code in the instance module, through `ext` |
| An instance needs a hook the core lacks | add a generic hook here, then use it from the instance |

Ask which of these a request is when it is not stated.

## Instance modules

Each job has a local Go module named `tq-<codename>`, kept wherever that job's files
live on the machine, with local git and no remote. It imports this module through a `replace` directive, embeds its own
`profile.toml`, and calls `tuiq.Run` with its options. `tuiq.WithRoots` names the folders
its profile covers; anywhere else `tq` shows local tickets alone. Its `CLAUDE.md` is the
only place that organisation's specifics are written down. Never copy text from an instance module
into this repository.

## Layout

| Path | Contents |
|---|---|
| `cmd/tq` | stock binary, which shows local tickets, and the demo profile of `tq demo` |
| `tuiq` | `tuiq.Run`, the one entry point: the sources a folder shows (`resolve.go`, `sources.go`, `local.go`) and the commands that run without the interface |
| `ext` | what an instance passes to `tuiq.Run` to add behaviour: `ext.Action`, `ext.Section` and `ext.Fields` so far |
| `ticket` | platform-neutral ticket model |
| `provider` | `Provider` interface and registry |
| `provider/fake` | in-memory provider with fixture tickets |
| `provider/local` | tickets kept in the `.tq` folder of a project, for one project or for all of them; their default profiles and the guide `tq guide` prints |
| `provider/jira` | Jira Cloud REST v3 client, field mapping, rich text to Markdown |
| `provider/ado` | Azure DevOps REST client, WIQL search, HTML to Markdown; reads and edits work items, adds comments |
| `profile` | TOML profile schema and loader |
| `internal/ui` | tabs, table, board, context menu, ticket view, status bar |
| `internal/query` | the `field=value` queries of the fake and local providers |
| `internal/registry` | the folders on this machine that have local tickets, with a colour each, kept in the configuration directory |
| `internal/checklist` | the buckets and items of a checklist queue, in a JSON file on this machine |
| `internal/arrange` | tickets of a queue grouped into buckets or lanes, shared by the interface and `tq order` |
| `internal/hit` | mouse messages to gestures on layer IDs |
| `internal/ops` | operation runner behind the status bar |
| `internal/prefs` | settings changed from inside the interface, saved per site |
| `internal/editor` | the comment box and the editor of a description, slate editors behind the `Box` interface, and a picture drawn in a ticket, behind `Picture` |
| `internal/drafts` | comments started and not sent, as Markdown, saved per site and ticket, with the pictures pasted into them |
| `internal/people` | people mentioned in sent comments, saved per site and offered after `@` |
| `internal/attach` | files read from tickets, kept per site in the cache directory |
| `internal/session` | the tickets open in the tabs of each running interface, kept per site in the cache directory for `tq tabs` |
| `internal/browser` | opens a URL in the default browser, and a file in the program for its type |
| `scripts/check-names` | the naming guard |

## Rules for the code

- Stay on the Charm stack. If a feature needs a UI library outside it, say so and get a
  decision before writing code. The one exception so far is slate
  (`github.com/lawsmd/slate`), the editor in the comment box. Only `internal/editor`
  imports it. See "Working on slate" below.
- `Model.Update` passes every message it has no use for to the comment box
  (`composerPass`), and `syncComposer` runs after every message to open the box for the
  ticket on screen, to place it, and to cover it while a menu or form is open. A message
  dropped on the way leaves the box frozen. The box is a border with the editor inside
  it. The editor holds the text of the comment and nothing else: the name of the box,
  the kinds of comment and the buttons are layers on the top of the border
  (`composerLayers`), and anything new the box needs to show or offer goes there too.
  The rows inside the border hold blank cells of the editor's colour and never text,
  which would wipe out the editor's image. The
  box scrolls with the ticket, and is pinned to the edge of the column when it is written
  in or holds text, so `placeBox` decides where it is for the frame and for
  the editor alike. `TestCommentBoxFitsEveryPane` checks the box across pane sizes and
  scroll positions.
- A comment box that leaves the screen is closed by `Model.retire`, off the UI goroutine:
  closing ends a page in a browser and, under a multiplexer, waits before it wipes the
  image. Boxes close in order, and the command that opens the next box waits for the
  last to have closed. Never call `Box.Close` from `Update`.
- A write names each request before making it, through the `report` function that
  `Model.write` passes, so the status bar says which request the user is waiting on.
- tui-q gives the comment box cells counted from the top left of its own window and
  knows nothing about the terminal or multiplexer it runs in. Code for one terminal or
  multiplexer (where the pane sits on the screen, the pixel size of a cell, how the
  image reaches the screen) belongs in slate, behind `bubble.Painter` and `bubble.Host`.
  `README.md` lists where the box works; update it when slate gains a host.
- A platform that takes comments implements `provider.Commenter` and names the format it
  wants. The interface writes Markdown and never builds a platform's format itself.
  `CommentKinds` returns the kinds of comment the box lets the user pick from, taken
  from `comment_kinds` in the profile with `provider.PickKinds`, or none on a platform
  with one kind.
- A platform that takes pictures with a comment implements `provider.PictureCommenter`.
  The comment names each picture by its file name, and the provider stores the files,
  puts its own names in the comment, and takes the files away again when the comment is
  not added. slate reads the clipboard and `internal/drafts` keeps the file.
  `Store.AddPicture` and `Store.Picture` are called from the editor's goroutines, so they
  never touch the text the store holds. `Store.Picture` gives a file for a bare name in
  the draft's own folder and for nothing else, since another program can write any name
  into a draft. Remove a draft with `Store.Clear`, which takes its pictures too.
- Every frame is a tree of Lip Gloss layers. Anything clickable is a layer with an ID;
  `internal/hit` reports gestures against those IDs. Give every layer an explicit `Z`:
  layers that share a z-order are drawn in no fixed order.
- A control is drawn with its colours swapped while the mouse is over it. Every layer of
  the frame passes through `Model.lit` in `compose`, which does this for the kinds of ID
  listed in `hot` (`internal/ui/hover.go`). A new button, mark or clickable label takes
  the effect by having its kind added there, and needs nothing where it is drawn. Tabs,
  rows and cards are left out on purpose.
- A form asks for a line of text with `lineField` (`internal/ui/lineinput.go`), never
  huh's `Input`, which has no selection. Shift and the arrows, ctrl+a and a drag of the
  mouse select its text. Text wider than the field wraps at spaces onto up to `lineRows`
  rows, and up and down move between them. An action fills in its form with
  `ext.Action.Values`. `formLayers` finds where the text is drawn (`placeLines`), and
  a change made with the mouse is sent through the form (`formRedraw`), since huh's group
  draws its fields again only when it gets a message.
- A left drag that begins on anything but a ticket tab, a card or the edge of a column
  selects text (`internal/ui/selection.go`). The selection is held in cells of the window:
  `Model.render` draws them in reverse video, and the release copies what the last frame
  showed in them (`Model.selected`). No view keeps a plain copy of its text for this.
  `render` leaves alone the cells of the comment box and of a picture
  (`Model.imageRects`), since a cell written under an image wipes it. Anything new that
  can be dragged is given its drag in `startDrag`, before the selection takes it, and
  anything new drawn as an image is added to `imageRects`.
- Bubble Tea calls `View` after every message, and the terminal sends a message for every
  cell the mouse crosses, so what one message costs is paid many times a second.
  `compose` gathers the layers and gives them to the root in one `NewLayer` call: Lip
  Gloss measures every layer of the tree again on each `AddLayers`. `Model.Update` handles
  a move of the mouse with no button down apart from the rest, and `View` returns the
  last frame when that move left the same control lit (`still`, `fresh`). Rendered
  Markdown is kept by text and width (`rendered` in `markdown.go`), and a command that
  reads a ticket renders it before returning (`Model.prewarm`). The benchmarks in
  `bench_test.go` time one message in each view: run them before and after a change to
  how a frame is built.
- Every provider call goes through `Model.start` in `internal/ui`, never straight from
  `Update`, with a mode from `internal/ops`. `ops.Wait` is a read the user asked for and
  `ops.Write` is a change: both refuse input until they end. `ops.Background` is any
  other read and leaves input free. A queue is read in the background, and the queue
  view refuses input while a read of it is running (`queue.loads`).
- While input is refused (`Model.blocked`) the frame is drawn grey above the status bar,
  and the status bar names the request. Check `blocked` in one place for each kind of
  input, at the top of its case in `Model.update`, and not in the handlers under it.
- The interface reads a ticket and the moves open to it together, through `Model.read`,
  every time it shows a ticket or reads one back after a write. A platform that can do
  that in fewer requests than `Get` and then `Transitions`, or at the same time,
  implements `provider.Loader`. Requests a provider makes at the same time must leave
  what it remembers in the same state as making them in order.
- The platforms' HTTP clients use `provider.Transport`.
- A frame must be exactly the size of the pane. `TestFrameMatchesPaneAtEverySize` checks
  this; extend it when a view is added.
- An instance action runs through `Model.doAction`, which locks input and shows the
  steps the action reports. The core never learns what an action does.
- The `[[button]]` tables of a local project's `config.toml` are actions made by
  `Settings.Actions` in `provider/local`, each of which sets a status. Their buttons are at
  the foot of the sidebar, and they have no keys.
- When the sidebar is taller than the pane, the buttons that end it stay at the foot of the
  pane and its other lines scroll above them (`ticketTab.sideFoot`).
- A platform whose tickets show files implements `provider.AttachmentReader`, lists the
  files in `Ticket.Attachments`, and writes `Attachment.Ref()` where the body or a comment
  shows one. The ticket view opens pictures only (`Attachment.Image`), and a file is
  stored under an extension taken from its media type, never from its name: opening any
  other file would start whatever program its type belongs to.
- With `pictures = true` in the profile, the ticket view draws a picture under the line
  that names it. `mainLines` holds rows of blank cells for it (`Styles.Picture`) and an
  entry in the labels with `pic` set, and `syncPictures` runs after every message, as
  `syncComposer` does: it reads a picture whose line has come into view, tells each one
  where its rows are, and covers them under a menu or form. The rows hold blank cells and
  never text. `Model.Update` passes the pictures every message it has no use for
  (`picturePass`). `TestPictureFitsEveryPane` checks the rows across pane sizes and scroll
  positions.
- A platform that can read the history of a ticket implements `provider.RecentReader`,
  which a queue with `recent = true` loads through `arrange.Own`. The queue is one bucket
  that holds every ticket, made by the profile loader, so it pages as any bucket does.
- A platform whose tickets link to other tickets lists them in `Ticket.Links` on a full
  load, each with the relation worded from the ticket's side ("blocks", "is blocked by").
  `provider/ado` lists none yet. With `links = true` in the profile the sidebar lists
  them (`linkLines`), and a click on a key opens the ticket through `Model.openTicket`,
  as a click on a row does.
- A field that holds another ticket has the kind `ticket.KindTicket`, and its value has
  the ID of that ticket and its key and title as the text. A platform that gives a field
  this kind implements `provider.Finder`. The interface sets the field from the tag box
  (`picker.one`), which then lists the tickets `Find` returns and writes the one picked
  at once. `provider/jira` gives the kind to the parent alone.
- The sidebar fields of a ticket are the profile's and then the instance's that apply to
  it (`ext.Fields`, `ticketTab.sideFields`). Read them through `sideFields`, never from
  `prof.Ticket.Sidebar`.
- Started on one ticket (`Model.only`), the interface loads no queue. It has ticket tabs
  and the jump box, and its last tab cannot be closed (`lastTab`): there is no queue to
  show in its place.
- The interface shows one source or more (`ui.Source`; `source` in
  `internal/ui/source.go`): a profile, its provider, what is kept for its site, and the
  instance's actions, sections and fields. A queue, a ticket tab, the comment box and
  the tag box each hold the source they belong to. A ticket is named by its source and
  its ID together (`ticketTab.is`), and a message that names a ticket carries the
  source. A provider call uses the source of the queue or tab it acts on, taken when
  the user asked: a read returns after the user may have moved. Never reach for "the"
  provider through the tab on screen.
- The jump box and `tq LINK` ask each source that says the text is its own
  (`provider.Owner`) before the rest (`Model.resolve`, `ticketArg`). `provider.KeyRef`
  takes any `ABC-123`, so without this a platform would claim the key of a local ticket.
- A source names a ticket to another program with `Source.Ref`, the key unless it gives
  another. Local tickets give `project/KEY`. `tq order`, `tq tabs` and the editors
  listed by `slate ls` use it.
- A platform whose tickets other programs change implements `provider.Watcher`.
  `Stamp` makes no request over a network. The interface asks every `Options.Poll` as an
  `ops.Quiet` operation, which the status bar and the log leave out. A stamp that has
  not changed is handled before `update` and reuses the last frame, as a move of the
  mouse does (`Model.polled`). One that has changed reads the queues of that source and
  the ticket on screen again without greying them (`readAgain`). Nothing is asked while
  a write, a form, a menu, the tag box or a drag is in progress (`Model.held`).
- A platform that takes new tickets implements `provider.Creator`. The queue row then
  has `new` (`internal/ui/create.go`): a form built from `NewFields`, and `Create`
  through `Model.write`.
- `Ticket.Colour` marks the group a ticket belongs to. A row and a card draw it as a
  block in their first cell and on the key (`tinted`), inside the layer they already
  are.
- `provider/local` keeps tickets in the `.tq` folder of a project: entries in
  `tickets.toml` and one file each in `tickets/`. `provider/local/guide.md` gives the
  form, and `tq guide` prints it: change the two together. A write takes `.tq/.lock`,
  reads the file again, writes the one ticket with the package's own writer over the
  span of that ticket, checks that the result reads back as every other ticket
  unchanged, and renames a new file into place. Keep that order. A file the package
  cannot read is shown as a ticket that says why, and is never written. Run
  `go test ./provider/local -run '^$' -fuzz FuzzSpans -fuzztime 60s` after a change to
  the scanner or the writer.
- `internal/registry` lists the folders that have local tickets, in
  `tui-q/projects.toml` in the user's configuration directory. `tq all` reads it. Only
  `tuiq/local.go` writes it, when a store is opened or its first ticket made. A program
  that only looks (`tq guide`, `tq order` in a folder with no tickets) writes nothing,
  there or in the folder.
- `tuiq.resolve` decides what a folder shows and touches no disk but through the
  function it is given. The cases are in `resolve_test.go`: add one with any change.
- With `body = "slate"` in the profile's `[ticket]` table, a ticket whose description
  the platform keeps as Markdown (`ticket.KindMarkdown` on the spec of the body) has the
  description edited in place (`internal/ui/body.go`). The ticket has two parts
  (`ticketTab.part`), and `mainColumn` returns where the editor goes (`mainCol.editor`).
  `syncEditors` runs after every message in place of `syncComposer`: one editor is open
  at a time, the editor of the description or the comment box, and the one that goes is
  retired before the other is asked for. The rows under the editor hold blank cells in
  the colour `Box.Background` reports and never text. The editor is covered under a
  menu, a form and the tag box, and while input is refused, since the grey frame writes
  every cell. `TestBodyEditorFitsEveryPane` checks it across pane sizes.
- What the user types in a description is kept in `Model.saves` by source and ticket
  until the program ends. It is written `bodyDelay` after the last change as
  `ops.Background`, one write of a ticket at a time, and at once when the editor
  closes. `Model.Close` writes what is left and returns the error. A read that brings
  another description goes through `bodyRead`: a text tq wrote is no news, an editor
  with nothing unsaved takes the new text with `Box.SetText`, and unsaved text is kept
  and the status bar says so. Never set the text of an editor that holds unsaved text.
- A profile never holds a secret. It names the environment variables that do.
- A queue with `layout = "checklist"` reads nothing from the platform. Its buckets and
  items are in one JSON file (`internal/checklist`), which `tuiq` gives its full path
  before the interface starts. The queue holds a `checklistView` in place of tickets
  (`internal/ui/checklist.go`). A change goes through `Model.checkChange`, which reads the
  file, makes the change and writes the file whole, so a change made by a sync or by
  another `tq` is kept. The file is written at once, outside `Model.start`: it is no
  request to a platform. `TestChecklistFitsEveryPane` checks its frames.
- `tq order` tells an LLM agent the order to work in. It prints key, status and title for
  each ticket. Do not add other fields, full ticket loads or writes to it: the agent reads
  and changes tickets through its own access to the platform, and local tickets in
  their files. `tq new` is the one command that writes, and it makes local tickets only.
- `tq tabs` tells an LLM agent which tickets are open in the running interfaces.
  `syncSession` runs after every message and writes the session file only when a tab
  has changed. The command prints key, status and title for each ticket, and relation,
  key and status for each of its links. Do not add other fields or ticket text to it,
  and do not have it ask the platform anything. It names an interface by its process
  ID and never by a pane: slate's listing of editors ties a process to its pane.

## Working on slate

slate is a separate product with its own repository, and it is used outside tui-q. The
two stay separate repositories. The agent working on tui-q is still the one expected to
fix and extend slate when tui-q needs it, so the work does not pass back and forth
between agents in two projects.

- Find where slate is cloned on the machine before starting (the agent's memory records
  it). Work in that clone, commit there, and push it to its own remote. On a machine
  with no clone, clone it beside this repository with
  `gh repo clone lawsmd/slate ../slate` and give it the same repo-local git identity.
- Change slate only in ways that make sense for slate as a general editor: a bug fix, or
  a feature another program embedding slate could use too.
- A problem that only tui-q's use of slate has is solved in `internal/editor`, not in
  slate.
- After pushing a slate change, update the dependency here with
  `go get github.com/lawsmd/slate@<commit>` and `go mod tidy`. Do not commit a `replace`
  directive that points at a local clone.
- To try a slate change in `tq` before it is pushed, add
  `replace github.com/lawsmd/slate => <clone>` to the `go.mod` of the module being
  built, an instance or this one, and take it out afterwards.
- Push slate before pushing a tui-q commit that needs the new slate version.

## Commands

```
go run ./cmd/tq            show the local tickets of the folder it is started in
go run ./cmd/tq demo       run the demo against the fake provider
go run ./cmd/tq demo DEMO-104   start on one ticket, named by a link, key or number, and load no queue
go run ./cmd/tq check      read every queue once and print it, with no interface
go run ./cmd/tq order      print the tickets of each queue in working order, for an LLM agent
go run ./cmd/tq tabs       print the tickets open in each running tq, for an LLM agent
go run ./cmd/tq all        show the local tickets of every project on the machine
go run ./cmd/tq new TITLE  make a local ticket in this folder and print its name
go run ./cmd/tq guide      print how local tickets are kept, for an LLM agent
go test ./...              tests
go test ./internal/ui -run '^$' -bench .    what one message costs in each view
go vet ./...               static checks
git config core.hooksPath .githooks    turn the hooks on in a new clone
```

The implementation plan and its phases are in `docs/plan.md`.
