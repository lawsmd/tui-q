# Local tickets

`tq` keeps the tickets of a project in files inside the project folder. An agent reads and
edits those files as text. This guide gives their form and says what `tq` does with them.

## Files

| Path | Contents |
|---|---|
| `.tq/config.toml` | Settings of the project. Optional. |
| `.tq/tickets.toml` | Tickets as `[[ticket]]` tables. |
| `.tq/tickets/DEMO-7.md` | One ticket: TOML between two lines of `+++`, then its description in Markdown. |
| `.tq/pictures/` | Pictures pasted into comments in `tq`. Other pictures may be kept here too. |
| `.tq/.lock` | Present while `tq` writes. Leave it alone. |

A project may keep tickets in the list, in files of their own, or in both. Put a short task
in `tickets.toml`. Give a ticket its own file when its description is long.

## Keys of a ticket

| Key | Value |
|---|---|
| `key` | The prefix of the project, `-` and a number: `DEMO-7`. Required in the list. In a ticket file the name of the file is the key, and `key` may be left out. |
| `title` | String. |
| `status` | One of the statuses of the project. A ticket with none has the first, `Open`. |
| `priority` | Integer from 1 to 5. 1 is the highest. A ticket with none has 3. |
| `tags` | List of strings. |
| `created`, `updated` | TOML date and time, such as `2026-03-01T09:00:00Z`. A ticket with none has the time its file last changed. |
| `body` | The description, in Markdown. For a ticket in the list only. In a ticket file the description is the text after the closing `+++`. |

Any other key is a custom field. `tq` edits a custom field that holds a string or a list of
strings, and shows any other value as the file has it.

`tq` lists open tickets before finished ones, and finished ones by `updated` with the newest
first. It sorts open tickets by `priority`, then by `created` with the oldest first, then by the
number in the key.

## A ticket in the list

```toml
[[ticket]]
key = "DEMO-7"
title = "Rotate the API keys"
status = "In progress"
priority = 2
tags = ["security"]
created = 2026-03-01T09:00:00Z
updated = 2026-03-02T14:30:00Z
body = """
Rotate the keys of the staging account first.
"""

[[ticket.comment]]
at = 2026-03-02T14:30:00Z
by = "agent"
body = """
Staging is done.
"""
```

## A ticket in its own file

`.tq/tickets/DEMO-8.md`:

```markdown
+++
title = "Write the migration plan"
status = "Open"
priority = 1
tags = ["database"]
created = 2026-03-03T10:00:00Z
updated = 2026-03-03T11:00:00Z

[[comment]]
at = 2026-03-03T11:00:00Z
by = "agent"
body = """
The draft is below.
"""
+++

# Plan

1. Copy the table.
2. Switch the readers.
```

## Adding a ticket

`tq new` picks the key and writes the ticket:

```
tq new "Title" [--priority N] [--status S] [--tag T] [--body TEXT | -] [--file | --list]
```

`--body -` reads the description from standard input. `--file` gives the ticket a file of its
own and `--list` adds it to `tickets.toml`. With neither, the `new` setting of the project
decides.

To add a ticket by hand, find the highest number in a key with the prefix of the project,
looking in `tickets.toml` and at the names in `.tq/tickets/`, and use the next number. Never
give a ticket a key that another ticket has or had. Then add a `[[ticket]]` table at the end
of `tickets.toml`, or create `.tq/tickets/DEMO-9.md`.

## Showing a picture

Name the file in the description or in a comment, on a line of its own, with its path from
the folder of the ticket's file:

```markdown
![The gate](../../pictures/gate.png)
```

`tq` draws the picture in the ticket when `config.toml` has both of these:

```toml
[ticket]
body = "text"
pictures = true
```

The description is then text, with the comments under it, and is changed in the file. PNG,
JPEG and GIF files are drawn. A path with a space goes between `<` and `>`.

`tq` copies a picture pasted into a comment to `.tq/pictures/` and names it from there:
`pictures/NAME.png` in `tickets.toml` and `../pictures/NAME.png` in a ticket file.

## Moving and prioritising a ticket

Change `status` to move a ticket and `priority` to change its place in the working order,
and set `updated` to the time of the change.

The statuses are `Open`, `In progress` and `Done` unless `config.toml` lists others. A
ticket whose status is listed in `done` is finished. `tq` shows it in the Done queue and
leaves it out of `tq order`.

## Adding a comment

In `tickets.toml`, add a `[[ticket.comment]]` table after the keys of the ticket and after
its earlier comments. In a ticket file, add a `[[comment]]` table at the end of the front
matter, before the closing `+++`.

| Key | Value |
|---|---|
| `at` | TOML date and time of the comment. |
| `by` | Author, a string. An agent sets it. `tq` shows a comment with no `by` as written by `me`, the person at the keyboard. |
| `body` | The text, in Markdown. |

## Settings

Every key of `.tq/config.toml` is optional.

| Key | Value | Default |
|---|---|---|
| `prefix` | Prefix of the keys of new tickets. | The letters and digits of the folder name in upper case, from its first letter on. `TASK` for a name with no letter. |
| `name` | Name `tq` shows for the project. | The folder name. |
| `colour` | `#rrggbb`. Marks the tickets of the project in `tq all`. | A colour `tq` picks. |
| `statuses` | The statuses, in order. | `["Open", "In progress", "Done"]` |
| `done` | The statuses that mean finished. | The last status. |
| `new` | `"list"` or `"file"`: where `tq` puts a new ticket. | `"list"` |

A `[[button]]` table adds a button to the view of a ticket. A click on it, or its key, sets
the status of the ticket:

```toml
[[button]]
name = "Close"
status = "Done"
key = "d"
```

| Key | Value |
|---|---|
| `status` | The status it sets, one of `statuses`. Required. |
| `key` | A lower-case letter or a digit. Required. Each button has its own, and `c`, `e`, `n`, `o`, `q` and `r` are taken by `tq`. |
| `name` | The text of the button. The status when left out. |

The button is in the row over the title and in the menu of a row or card. A ticket that has
the status already is shown without it. The status bar names the key at its right end. After
the status is set, the status bar says so when the ticket has no comment by the person at the
keyboard. `tq` reads the buttons when it starts, and `tq all` shows none.

The file may also hold `[[queue]]`, `[ticket]` and `[fields.NAME]` tables, written as in a
tui-q profile. They replace the queues, the ticket view and the fields `tq` shows by
default. `tq` reports any other key as an error.

## What tq rewrites

When `tq` changes a ticket it writes that ticket again and keeps every other byte of the
file. In `tickets.toml` it writes from the `[[ticket]]` line of the ticket to the last line
of its last comment. In a ticket file it writes the front matter, and the description when
the description is what changed.

`tq` writes the keys of the ticket in a fixed order, and a TOML comment (`#`) inside the
ticket is lost. Comments and blank lines between tickets stay.

`tq` changes `tickets.toml` only when each ticket is a `[[ticket]]` table with its own keys
and its `[[ticket.comment]]` tables under it. It reads tickets written as an inline array
(`ticket = [...]`) and refuses to change them.

`tq` shows a ticket it cannot read as a ticket whose title says what is wrong, and never
writes to it. The causes are TOML that does not parse, a ticket in the list with no `key`
or with the `key` of another ticket, a ticket file whose `key` differs from its name, front
matter with no closing `+++`, and a key with a value of the wrong type.

## Editing while tq runs

A running `tq` reads the files again within about 2 seconds of a change.

A description that is open in a `tq` editor is listed by `slate ls` as `body of DEMO-7`.
While it is listed, change it with `slate edit` and leave the file on disk as it is.

## Commands

| Command | Prints |
|---|---|
| `tq order` | The open tickets of the project in working order: key, status and title. |
| `tq all order` | The same for every project on this machine. |
| `tq tabs` | The tickets open in each running `tq`. |
| `tq guide` | This guide. |
