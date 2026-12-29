# Keys

| Key            | Action                                           |
| -------------- | ------------------------------------------------ |
| `1` `2` `3` `4`, `tab` `shift+tab` | tabs: Agenda, Issues, Code, Inbox |
| `d` `w` `m`    | Agenda by day / week / month                     |
| `←` `→`, `h` `l` | previous / next day or week (Month: day)       |
| `t`            | Agenda, today (from any tab)                     |
| `↑` `↓`, `j` `k` | move selection (Month: a week)                 |
| `pgup` `pgdn`  | a page (Month: previous / next month)            |
| `g` `G`, `home` `end` | first / last item                         |
| `enter`        | details (with description and comments where the source has them; Month: open that day) |
| `←` `→`        | in the details: previous / next item             |
| `↑ ↓` `space`  | in the details or help: scroll                   |
| `esc`          | close details / help, clear the search           |
| `o`            | open the item URL in the browser (`$BROWSER` if set, else `xdg-open` / `open`) |
| `x` / `u`      | dismiss (messages: mark done) / undo the last dismiss or snooze |
| `p`            | pick to work on today / take it back             |
| `z` / `Z`      | snooze: hide until tomorrow / next Monday        |
| `U`            | dismissed and snoozed items: `enter` brings one back |
| `D`            | message: draft a reply (saved as a draft, never sent), if its source can; for IMAP mail you write it in your editor |
| `I`            | message: mark as read at the source, if it can   |
| `L`            | Gmail over IMAP: label the thread                |
| `#`            | IMAP mail: mark the thread read and move it to the trash |
| `e`            | in a message thread: expand / fold older messages |
| `r` / `R`      | refresh / also on-demand sources (like mail read by an AI) |
| `/`            | search titles, statuses, sources and mail (enter keeps it, esc clears it) |
| `f`            | this tab's filters, see [Filters](design.md#screens) |
| `S`            | [standup](#standup): `y` copies it, `e` edits it, `r` writes it anew |
| `s`            | settings. Sources: add (`a`), edit (`enter`), delete (`x`), sign in to Gmail (`o`); `→` for notifications: choose (`enter`), test (`t`) |
| `?`            | help                                             |
| `q`            | quit (asks again while a reply is drafted or mail is being changed) |

The footer always lists the keys of what is on screen, as many as fit;
`?` lists them all. In the details, `x`, `z`, `I` and `← →` keep the popup open
on the next item, so you can go through a list without leaving it; a
mail's thread only loads when you press `enter` there, since reading it
with an on-demand source takes a slow run, and `esc` while it loads stops that run.

`I` and `#` take the message off the list at once and change it at its source
in the background; the status bar says so meanwhile. If that fails, the footer
says why and the message comes back.

Picking (`p`, on any tab or in the details) puts an item in **Picked**, at
the top of today's Day view, in the order you pick them: your plan for the
day, rather than what the trackers find important. Any item can go there,
also one without a due date or a mail that asks nothing, and the filters
don't hide it (only a search and "Hide finished" do). It stays, over the
coming days too, until you press `p` again or its source no longer lists it;
the heading says how many are from before today. Only docket knows of it.

Dismissing (`x`) only hides the item in docket: its source is not
touched. It stays hidden across syncs and restarts; `u` brings back the last
ones you hid this session, `U` lists every hidden item (while its
source still returns it) to bring back any one, and
`docket --reset-dismissed` brings back all.

Snoozing hides an item the same way, but only until tomorrow (`z`) or next
Monday (`Z`); `U` says until when.

A hidden item also comes back by itself when it asks for you again: it
starts to need you (the checks of your pull request now fail), or its source
stopped listing it and lists it again (you reviewed, and your review is
requested once more). docket has to see it gone for that: if both happen
between two refreshes, or while docket is closed, it stays hidden.

## Standup

`S` writes what to say at the daily standup, as plain text:

- **Done** since the start of the last working day (on a Monday, Friday):
  your pull requests that were merged, the ones you reviewed and the issues
  assigned to you that were closed. GitHub and Jira are asked when you press
  `S`; other sources can't tell, and the popup names them.
- **Today**: what you picked with `p`. If you picked nothing, your issues in
  progress, at most 5: the highest priority first, then the soonest due. The
  popup says how many there are.
- **Needs attention**: overdue issues, and your pull requests with failing
  checks or changes requested.

Mail is always left out, even if picked, so no subject ends up in a team
channel. Read the text before you share it all the same.

`e` opens it in your editor (`$VISUAL`, `$EDITOR` or `vi`), to add what no
tracker knows. What you wrote stays until you quit, the day ends or `r` writes
it anew. `y` copies it through the terminal, which some don't allow; then use
`docket --standup`, which prints the same text, e.g.
`docket --standup | wl-copy` (or `pbcopy`, `xclip -selection clipboard`).

docket doesn't know public holidays: the day after one, Done starts at the
holiday.

## Troubleshooting

- A red source in the status bar (`Jira failed`) has its full error, and
  each source's last sync, in `?`.
- `docket --print` (add `--all` for on-demand sources such as mail) runs the sources outside the TUI
  and prints errors plainly.
- Details, including any items dropped as invalid, are in
  `~/.local/state/docket/docket.log`.
- docket needs a terminal of at least 60×15; the detail panel on the right
  appears from 110 columns, a third of the width (at least 38 columns).
- `o` does nothing visible (WSL, a minimal Linux): set `$BROWSER` to the
  program that opens links, e.g. `BROWSER=wslview`.
- `can't read the keyring` or `save … to the keyring` (a server, WSL, a
  desktop without GNOME Keyring or KWallet): Linux has no keyring docket can
  reach. Either set each token in the environment instead, as
  `$DOCKET_<NAME>_<KEY>` (see [Configuration](configuration.md#settings-and-configtoml))
  and leave it empty in the form, or start a keyring for the session:
  `dbus-run-session -- sh -c 'gnome-keyring-daemon --unlock && docket'`
  (it reads the keyring's password on standard input). The Google sign-in
  saves its token in the keyring, so it needs the second way.
