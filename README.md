# tui-q

A terminal UI for working ticket queues with the mouse. The command is `tq`.

Queues are tabs across the top. Clicking a ticket opens it in a second row of tabs. A
status bar at the foot of the pane, under a rule, shows what the program is doing. While
it waits on a request the user asked for (a ticket opening, a queue being read again, a
change being written to the platform), the view is drawn grey and input is locked until
the request ends.

It is built on [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and
[Bubbles](https://github.com/charmbracelet/bubbles).

## Status

Early. The shell, the table view, and a read-only ticket view work against an in-memory
demo provider. Platform providers, boards with drag and drop, and writes are planned; see
`docs/plan.md`.

## Comments

Every ticket view has a comment box under the heading of the comments, beside the newest.
It is a grey border named "Write a comment" around an editor, and the editor holds the
text of the comment and nothing else. `c` or a click in the box gives it the keyboard,
and it grows while it is written in. `ctrl+s`, `ctrl+enter` or `send` on the border
posts the comment, `esc` gives the keyboard back to the ticket, and what was typed is
kept as a draft until it is sent or discarded.

The box stays in view while it is written in or holds text. Scrolled up the ticket, it
stays at the bottom of the pane with the description above it. Scrolled down, it stays at
the top with the comments passing under it. It shrinks as the ticket is scrolled away from
it, to a third of the column or ten rows, and grows again on the way back. `c` leaves the
ticket where it is, so a comment can be written beside the part it is about.

Each comment already on the ticket has `copy` at the right end of its top border. A
click puts the text of that comment on the clipboard as Markdown.

On a platform with more than one kind of comment, the profile can turn on a choice:

```toml
[provider]
comment_kinds = ["internal", "public"]
```

The box then shows the kinds on its border, after its name, and starts on the first. A click on a kind, or
`ctrl+k` while writing, picks the kind the comment is posted as. Jira has `public` and
`internal`, which a service project shows as a reply to the customer and an internal
note. Azure DevOps has one kind and takes the comment as Markdown.

Typing `@` and part of a name lists people to mention. The people of the ticket come
first: whoever commented on it, the most recent first, then whoever it is assigned to,
reported it or is mentioned in it. People mentioned in a comment sent before come next,
from a file kept per site in the user's configuration directory (`tui-q/people`). Last
come the people the platform finds: Jira searches the people who can see the ticket and
Azure DevOps the organisation's users. The platform is asked once for each name typed,
and a blank `@` asks it nothing when the ticket or the file has someone to offer.

Typing the name of an emoji between colons, as in `:tada:`, puts the emoji in the text,
here and in a description edited in place. The names are the ones GitHub and Slack use.
A colon and two characters list the emoji that fit, and `ctrl+z` straight after brings
the name back as typed. The comment holds the emoji itself, so every platform shows it.

`tab` puts a list item under the one above it and `shift+tab` takes it out again, in both
editors. The second level of a numbered list shows letters and the third Roman numerals.
The text itself holds digits, the one form Markdown has. Jira shows letters for them, and
the ticket view of `tq` shows the digits.

The box is a [slate](https://github.com/lawsmd/slate) editor. It needs Microsoft Edge or
Chrome on the machine.

### Pictures in a comment

Copy a screenshot and press `ctrl+v` in the box. The picture goes on a line of its own
and is drawn under it. Use `alt+v` in a terminal that sends nothing for `ctrl+v` when the
clipboard holds a picture. When the clipboard holds text as well, the text is pasted.

The picture is kept with the draft, so it is still there after `tq` is closed. Sending
the comment stores it: Jira gets it as an attachment of the ticket, which the comment
shows, and a local ticket gets a copy in `.tq/pictures`, which the comment names.
Discarding the comment removes it. Azure DevOps takes no pictures from the box yet, and
the status bar says so.

In a Jira service project, look at a reply with a picture in the customer portal before
relying on it: a customer may see less than the ticket shows.

Reading the clipboard is tested on Windows. Linux needs `wl-paste` or `xclip`, and macOS
uses `osascript`.

### Other programs

While the box is open, another program run by the same user can read and change the
draft with `slate ls`, `slate read` and `slate edit`. Set `SLATE_LINK=0` to turn that off.

### Terminals and multiplexers

slate draws the box as a Sixel image, so where the box works depends on what passes that
image to the screen.

| Where `tq` runs | Comment box |
|---|---|
| Windows Terminal 1.22 or later | works |
| Herdr, inside Windows Terminal | works; slate writes the image to the terminal behind Herdr |
| tmux, Zellij | does not open; they drop the image |

In Herdr, set this in `config.toml` and apply it with `herdr server reload-config`.
Without it the box blinks when the window comes back to the front:

```toml
[ui]
redraw_on_focus_gained = false
```

The rest of `tq` runs in any terminal that reports mouse events. slate's README says how
to add another multiplexer.

## Pictures

A picture that a ticket shows in its body or in a comment is a line with the name of the
file, `[image: name.png]`. A click on the line reads the file once, keeps it in the cache
directory, and opens it in the program the machine opens pictures with.

The profile can ask for the pictures to be drawn in the ticket as well. This is an
experiment:

```toml
[ticket]
pictures = true
```

A picture is then read when its line first comes into view and drawn under the line, no
wider than the column and at most 24 rows high. A larger picture is scaled down, and a
click on it opens the file at full size. The picture scrolls with the ticket. PNG, JPEG
and GIF files are drawn; any other picture keeps its line only.

slate draws a picture as it draws the comment box, as a Sixel image, so pictures are
drawn in the terminals where the box works. Elsewhere they keep their lines.

## Linked tickets

A ticket read from Jira carries its links to other issues. The profile can list them in
the sidebar of the ticket view:

```toml
[ticket]
links = true
```

The Links section shows each relation once, in Jira's words for this ticket's side of it
("blocks", "is blocked by"), and under it the tickets that have that relation: key and
status on one line, title on the next. A click on a key opens that ticket in a tab,
whichever project it is in. A ticket read from Azure DevOps lists no links yet.

## Parent, labels and components

A field of the profile can hold another ticket. Jira's parent is one:

```toml
[ticket]
sidebar = ["status", "assignee", "parent", "labels", "components"]

[fields.parent]
id = "parent"

[fields.labels]
id = "labels"

[fields.components]
id = "components"
```

The sidebar shows the key and title of the parent. A click on the label opens a search
for the tickets that can be the parent: for a story, a task or a bug, the epics. The box
lists the open epics of the ticket's project before anything is typed. A key, a link or
a number finds that ticket, and words find the open epics whose titles have them, in any
project. Enter or a click sets the parent, and `clear` takes it off.

The labels are edited in the tag box, which searches the labels of the site as they are
typed. The components are picked from those of the project.

A field with no value is left out of the sidebar of a ticket whose edit screen in Jira
lacks it. An instance can also add fields for some tickets only, with `tuiq.WithFields`.

## Local tickets

`tq` keeps tickets of its own in files inside a project folder, with no platform behind
them. Started in a folder that no profile covers, it shows the local tickets of that
folder on three queue tabs: `Tasks` lists the open tickets, `Board` has a lane for each
status, and `Done` lists the finished ones. In a folder with no tickets the queues are
empty, and `tq` writes nothing there until the first ticket is made.

```
<project>/.tq/
  config.toml          settings of the project, optional
  tickets.toml         tickets as [[ticket]] tables
  tickets/DEMO-7.md    one ticket: TOML between two lines of +++, then its description
```

A ticket has a title, a description in Markdown, a status, a priority from 1 (the
highest) to 5, tags and comments. Any other key in the file is a custom field. A project
can keep tickets in the list, in files of their own, or in both. A to-do item fits in
`tickets.toml`, and a ticket whose description runs to pages is easier to work on in a
file of its own. `new = "file"` in `config.toml` makes that the place for new tickets.

The tickets of a project belong to the nearest folder upwards that has a `.tq` folder, so
`tq` started in `src/` shows the tickets of the repository above it.

| Input | Action |
|---|---|
| Click `new` on the queue row, or `n` | make a ticket from a title and a priority |
| Right-click a row, then `Set priority...` | change the priority |
| Drag a card to another lane of `Board` | change the status |
| Click `Tags` in the sidebar | add and remove tags |

Tickets are listed by priority, then by age with the oldest first.

### Description editor

The description of a local ticket is edited in place. Under the title of the ticket are
two switches, `Description` and `Comments (n)`. `Description` shows a
[slate](https://github.com/lawsmd/slate) editor that fills the column, drawn on the
terminal's own background, with the text of the description in it. `Comments (n)` shows
the comments and the comment box, as on a ticket of a platform. In a pane too narrow to
hold the sidebar beside the editor, the sidebar is under `Comments (n)` too.

| Input | Action |
|---|---|
| Click in the editor, or `e` | give the editor the keyboard |
| `esc` | give the keyboard back to the ticket |
| `ctrl+s` | write the description now |
| `c` | show the comments and write a comment |

`tq` writes the description to its file a second after typing stops, when the ticket
leaves the screen, and when the program ends. A write that fails is reported in the
status bar, the text stays in the editor, and the next change tries again.

A profile turns the editor on with `body = "slate"` in its `[ticket]` table. It applies
to a platform that keeps descriptions as Markdown, which today is local tickets. Where
the editor cannot open, the description is shown as text.

### Changes made by other programs

The files are text, and other programs are meant to edit them, an LLM agent among them.
`tq guide` prints the format, what `tq` rewrites when it changes a ticket, and the
settings of the folder it is run in. To tell an agent about local tickets, put this in
the instructions it reads on every run:

> This machine keeps project tickets in `.tq` folders. Run `tq guide` in a project
> folder before reading or changing them, `tq order` to see the open tickets in working
> order, and `tq new "Title"` to add one.

A running `tq` checks the files every 2 seconds and reads them again when they have
changed. A description changed on disk while its editor is open is given to the editor,
unless the editor holds text that is not written yet: that text is kept and written,
and the status bar says the file had changed.

While a description is open, `slate ls` lists its editor as `body of DEMO-7`, and
`slate read` and `slate edit` read and change the text in it.

### `tq new`

```
tq new "Rotate the API keys" --priority 2 --tag security
```

`tq new` makes a ticket in the project of the folder it is run in and prints its name,
the project and the key: `demo/DEMO-8`. The title is the one argument it needs.

| Flag | Effect |
|---|---|
| `--priority N` | from 1, the highest, to 5; 3 unless given |
| `--status S` | one of the statuses of the project; the first unless given |
| `--tag T` | a tag; give the flag once for each |
| `--body TEXT` | the description; `--body -` reads it from standard input |
| `--file`, `--list` | a file of its own, or an entry in `tickets.toml`, whatever `new` says |

### `tq all`

`tq all` shows the local tickets of every project on the machine together, for deciding
what comes first. `All tickets` lists the open ones with a column for the project, and
`Priorities` is a board with a lane for each priority from 1 to 5: dragging a card to
another lane sets the priority of its ticket. Each project has a colour, drawn as a block
at the left of a row or card and on the key. With more than one project listed, `new`
asks which one the ticket goes in.

`tq all order`, `tq all tabs` and `tq all check` are the commands for the same tickets,
and `tq all LINK` starts on one of them. Tickets of a platform are never in `tq all`.

`tq` keeps the list of projects in `tui-q/projects.toml` in the user's configuration
directory. A folder joins the list when `tq` opens its tickets or makes the first one, and
is given the next colour of a palette. `colour` in the project's `config.toml` wins over
the list, and the colours in the list can be edited by hand or by another program. A
folder that is still there with its `.tq` folder gone is dropped from the list. One that
cannot be reached, on a drive that is not connected, stays.

### `config.toml`

Every key is optional.

| Key | Value | Default |
|---|---|---|
| `prefix` | prefix of the keys of new tickets | the letters and digits of the folder name, in upper case |
| `name` | name shown for the project | the folder name |
| `colour` | `#rrggbb`, the colour of the project in `tq all` | a colour `tq` picks |
| `statuses` | the statuses, in order | `["Open", "In progress", "Done"]` |
| `done` | the statuses that mean finished | the last status |
| `new` | `"list"` or `"file"`, where a new ticket goes | `"list"` |

Each `[[button]]` table adds a button at the foot of the sidebar of a ticket that sets its
status with one click:

```toml
[[button]]
name = "Close"
status = "Done"
```

`status` is required, and `name` is the status when left out. A ticket that has the status
already is shown without the button. `tq all` shows no buttons.

The file can also hold `[[queue]]`, `[ticket]` and `[fields.NAME]` tables, written as in
a profile. `[[queue]]` tables replace the three queues, each key of `[ticket]` replaces
that key of the default ticket view, and a `[fields.NAME]` table adds or replaces a field.

## Try it

```
go run ./cmd/tq demo
```

`tq demo` shows made-up tickets from an in-memory provider, laid out as a platform's are.
`go run ./cmd/tq` alone shows the local tickets of the folder it is started in.

| Input | Action |
|---|---|
| Click a queue tab | show that queue |
| Click a ticket | open it in a ticket tab |
| Click the key of a linked ticket | open that ticket in a ticket tab |
| Click `x` on a ticket tab | close it |
| Click `X` in the top right corner | quit |
| Mouse wheel | scroll |
| Drag over text | select it; letting go copies it to the clipboard |
| Click `‹` or `›` on a bucket heading | previous or next page of the bucket |
| `tab`, `shift+tab` | next and previous queue |
| `esc` | back to the queue |
| `ctrl+w` | close the ticket tab |
| `r` | reload |
| Click `new`, or `n` | make a ticket, on a platform that takes new ones from `tq` |
| Click `go to ticket`, or `/` | type or paste a ticket number, key or link; `enter` opens it |
| `o` | open the ticket in the browser |
| `q` | quit |

`tq` takes every mouse event, so the terminal selects nothing in it. A drag with the left
button selects text line by line, and in a ticket it stays in the column it began in.
The text is copied when the button comes up, and `esc` cancels. `tq` writes the clipboard
with the OSC 52 sequence, which the terminal has to accept. A drag that begins on a
ticket tab, a card or the edge of a table column moves that instead.

## Profiles

A profile is a TOML file naming the platform, the queues, and the fields a ticket shows.
`cmd/tq/profile.toml` is the demo. Set `TQ_PROFILE` to the path of another file to load it
in place of the built-in one. The stock `tq` has no profile built in: with `TQ_PROFILE`
set it shows the queues of that file in every folder, with the local tickets of the
folder beside them when it has some.

A queue with `recent = true` lists the tickets you acted on lately, the latest first, 20
to a page: the ones whose status, tags or assignee you changed, and the ones assigned to
you or taken from you. Buckets with their own query can sit above them. The demo's
`Recent` tab is one. `docs/plan.md` gives the keys.

A queue with `layout = "checklist"` is a checklist kept on this machine, and reads nothing
from the platform. `+ bucket` adds a bucket, and the buckets are drawn one under
another. The heading of each has a switch that shows or hides the items checked off, and
a switch that sorts its items by when they were added or by when they last changed.
`+ item` under the last item of a bucket adds one. A click on `[ ]` checks an item off. The `⋮` of an item edits it, adds a note,
moves it to another bucket or deletes it. An item's notes are a bulleted list under it,
wrapped to the pane, and a click on a note edits, moves or deletes it. The `⋮` of a
bucket renames it, moves it up or down or deletes it. Each item records when it was added
and changed, and can hold further attributes, such as a priority, in the file.

The checklist is one JSON file, which `file` names. It may start with `~` and name
environment variables, and can sit in a folder another program syncs: every change reads
the file again before writing it. With no `file` it is kept in the user's config
directory. The gear `☼` beside `refresh` shows where the file is and copies its path.
`r` reads it again. `tq order` leaves a checklist out, and `tq check` prints
how many items it holds and where.

```toml
[[queue]]
name = "Todo"
layout = "checklist"
file = "~/Documents/tq/todo.json"
```

## `tq LINK`

```
tq https://example.com/browse/DEMO-104
```

`tq` followed by the link, key or number of a ticket starts on that ticket. It loads no
queue, which makes it quick to start on a site whose queues are slow. The ticket view is
the usual one: the ticket can be moved, assigned, edited and reloaded.

The top row holds a tab for each open ticket and the `go to ticket` box. A linked ticket
that is clicked, or a ticket named in the box, opens in a tab beside the first. `ctrl+w`
and the `x` on a tab close a tab while another is open, and the last tab stays. There are
no queue tabs, and `esc`, `tab` and `shift+tab` do nothing. `q` quits.

## `tq order`

`tq order` prints the tickets of each queue in the order the interface shows them, without
starting the interface. It is for an LLM agent that already has its own access to the
ticketing platform and needs to know what to work on next. A ticket is printed as its key,
status and title. The command never loads a ticket in full and never writes.

```
Working order from tq (fake)
Queues are listed in priority order, then buckets, then tickets. Number 1 is next.
This list gives order only. Read ticket details and make changes through your own
access to the ticketing platform, not through tq.

Queue 1: Unassigned (table, 4 tickets)
  1. DEMO-101  [Open]  Login page returns 500 after password reset
  2. DEMO-102  [Open]  Export to CSV drops rows with commas in the name
```

| Flag | Effect |
|---|---|
| `--queue NAME` | print one queue |
| `--limit N` | the most tickets printed for one bucket or lane, 20 unless given |

Queues are printed in profile order, and a table's buckets and a board's lanes in theirs.
Set `order = false` on a `[[queue]]` to leave it out, as the demo does for its overview
queue.

To tell an agent about the command, put this in the instructions it reads on every run
(for Claude Code, `~/.claude/CLAUDE.md`):

> Run `tq order` to see my tickets in the order I mean to work on them. Use it for order
> only. Read ticket details and make changes through your access to the ticketing
> platform.

## `tq tabs`

`tq tabs` prints the tickets open in the tabs of every `tq` running on the profile's site,
without starting the interface. It is for an LLM agent asked about the tickets on screen,
for example to draft a comment on one ticket from what another says. A ticket is printed
as its key, status and title, and each ticket it is linked to as the relation, the key and
the status. The command reads files that the running interfaces keep in the cache
directory. It asks the platform nothing and needs no credentials.

```
Tickets open in tq
Each block is one running tq, named by its process ID, with the tickets open in its
tabs. A * marks the ticket on screen. Under a ticket are the tickets it is linked to.
The comment box of the ticket on screen is the editor that "slate ls" lists with the
same process ID and ticket: read and change its draft with "slate read" and "slate edit".
This list gives keys, statuses and titles only. Read ticket details through your own
access to the ticketing platform, not through tq.

tq 50084
  1. DEMO-104  [In progress]  Webhook retries stop after the first failure
       blocks      DEMO-102  [Open]
       blocks      DEMO-107  [Waiting]
       relates to  DEMO-110  [In progress]
* 2. DEMO-102  [Open]  Export to CSV drops rows with commas in the name
       is blocked by  DEMO-104  [In progress]
```

A ticket's links are listed once `tq` has read the ticket in full, whether or not the
profile shows them in the sidebar. `slate ls` prints the same process ID beside the
comment box of the ticket on screen, which is how an agent finds the box to write in.

To tell an agent about the command, put this in the instructions it reads on every run:

> Run `tq tabs` to see the tickets I have open in tq and the links between them. The
> ticket marked `*` is on screen, and `slate ls` lists its comment box under the same
> process ID. Read ticket details through your access to the ticketing platform. Write a
> comment for me with `slate edit`. I send it myself.

## Instance modules

Anything specific to one organisation stays out of this repository. Each installation has
its own small Go module that imports this one, embeds its own profile, and calls
`tuiq.Run`:

```go
package main

import (
	_ "embed"
	"log"

	"github.com/lawsmd/tui-q/tuiq"
)

//go:embed profile.toml
var profile string

func main() {
	if err := tuiq.Run(tuiq.WithProfile(profile)); err != nil {
		log.Fatal(err)
	}
}
```

`tuiq.WithRoots` names the folders the profile covers, the ones the work in its queues
is done in:

```go
tuiq.Run(tuiq.WithProfile(profile), tuiq.WithRoots(`C:\work`, `D:\clients`))
```

Started in one of them, or in a folder under one, `tq` shows the queues of the profile.
When that folder has local tickets, their queues are tabs beside the profile's, and a
queue name the two share is shown as `Tasks, local`. Started anywhere else, `tq` shows local
tickets alone. Without the option the profile covers every folder.

## Development

```
git config core.hooksPath .githooks
go test ./...
```

The hooks run `scripts/check-names`, which refuses a commit that matches a private
denylist. See `CLAUDE.md`.
