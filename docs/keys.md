# Keys

Default bindings and their configuration names. The [user guide](usage.md) describes the workflows.

`?` outside text entry opens help at the section for the focused pane. `Ctrl+K` opens the command palette. Help shows the current bindings of every configurable action, including overrides. Keys without an action, such as `Ctrl+C` and the keys of the file picker, are fixed. Help lists them by name. The palette searches commands by name.

## Scopes

A scope is the pane or card where a binding applies. Cards and input fields handle their own keys. The client hides the actions the engine does not support.

| Scope | Focus |
| --- | --- |
| `global` | Workspace, outside cards and prompts |
| `tree` | Explorer |
| `editor` | SQL editor |
| `grid` | Result grid |
| `document` | Result document tree |
| `plan` | Plan view |
| `definition` | DDL view and compare view |
| `notebook` | Cell list in a notebook tab |
| `builder` | Diagram in a query builder tab |
| `list` | Lists in cards, and scrolling in detail views |
| `dialog` | Active card, connection picker, or form |

While the editor has focus, unmodified global keys type characters: `?`, digits, brackets, braces, commas, periods, semicolons, and apostrophes. Use a modified binding or the palette during text entry.

`return` is Enter. `digit` is any digit from `1` through `9`. Uppercase letters need Shift. `F` differs from `f`. A terminal sends `ctrl+digit` only with the kitty keyboard protocol.

`alt`, `meta`, and `option` are the same modifier. This reference and the help screen use Alt. Spaces separate key presses. `alt+p s` is Alt+P, then lowercase `s`. `C c` is uppercase C, then lowercase c.

`Ctrl+C` copies the editor selection or a mouse text selection. The mouse selection is cleared, and the editor selection stays. When nothing new is selected, `Ctrl+C` quits after asking about staged changes and open transactions, then about a connection that is in no config file. `Esc` closes a card, closes the completion list, and clears a workspace selection.

`Tab` accepts a listed completion; otherwise it moves focus. `Enter` inserts a newline in the editor. `Ctrl+V` pastes the system clipboard, and the terminal paste command does the same.

Some terminals merge `Ctrl+I` with Tab, `Ctrl+H` with Backspace, `Ctrl+M` with Enter, `Ctrl+[` with Escape, and `Ctrl+Shift+Z` with `Ctrl+Z`. Extended keyboard support depends on the terminal and any multiplexer. Use `Alt+Z` for editor redo, `Z` for grid redo, or the palette for those commands.

## Rebinding

Add overrides to [config.toml](configuration.md#keys). Each entry replaces the preset bindings of that action. Unlisted actions keep their defaults. `[]` removes every binding of the action.

```toml
[keys]
preset = "default"

[keys.global]
refresh-objects = []
run-at-cursor = ["ctrl+r", "f5"]

[keys.grid]
sort-column = ["o"]
```

The example removes the default F5 binding of `refresh-objects` and binds F5 to `run-at-cursor`. The palette still lists refresh.

Every registered action has a default binding. Some palette operations have no registered action or binding. See [palette operations](usage.md#palette-operations).

## Presets

`preset` under `[keys]` is the base key set. `default` is the key set in the tables of this page. `modern` has standard IDE shortcuts, no vim movement keys, and no `Ctrl+I`, `Ctrl+H` or `Ctrl+digit` chords. The Keys page of the settings writes `preset`. The palette rows `Keys: default` and `Keys: modern` switch the preset for the session only.

The `modern` chords that differ from `default`:

| Scope | Action | `default` | `modern` |
| --- | --- | --- | --- |
| `dialog` | `copy-ai-reply` | `ctrl+a` | `alt+c` |
| `dialog` | `copy-value` | `ctrl+a` or `y` | `c` |
| `editor` | `comment-lines` | `alt+c` | `ctrl+/` or `alt+/` |
| `editor` | `find-in-statement` | `alt+f` | `ctrl+f` |
| `editor` | `format-sql` | `ctrl+d` | `alt+shift+f` |
| `editor` | `redo-edit` | `ctrl+shift+z` or `alt+z` | `ctrl+y` or `ctrl+shift+z` |
| `editor` | `toggle-wrap` | `alt+l` | `alt+z` |
| `global` | `ai-fix-error` | `ctrl+h` | `alt+shift+a` |
| `global` | `apply-suggestion` | `alt+a` | `alt+m` |
| `global` | `begin-transaction` | `ctrl+b` | `alt+t b` |
| `global` | `close-connection` | `ctrl+w` | `alt+d w` |
| `global` | `close-tab` | `alt+w` | `ctrl+w` |
| `global` | `commit-transaction` | `ctrl+l` | `alt+t c` |
| `global` | `explain-analyze` | `ctrl+y` | `alt+e` |
| `global` | `export-csv` | `ctrl+s` | `alt+x c` |
| `global` | `export-json` | `ctrl+g` | `alt+x j` |
| `global` | `focus-editor` | `alt+p e` | `alt+g e` or `f7` |
| `global` | `focus-other-side` | `alt+p v` | `alt+g o` |
| `global` | `focus-result` | `alt+p r` | `alt+g r` or `f9` |
| `global` | `focus-sidebar` | `alt+p s` | `alt+g s` or `f6` |
| `global` | `go-to-connection` | `ctrl+digit` | `alt+g digit` |
| `global` | `move-tab-left` | `alt+shift+up` | `alt+shift+left` |
| `global` | `move-tab-right` | `alt+shift+down` | `alt+shift+right` |
| `global` | `move-tab-to-other-side` | `alt+p m` | `alt+g m` |
| `global` | `name-tab` | `alt+t` | `f2` |
| `global` | `new-builder-tab` | `alt+j` | `alt+n b` |
| `global` | `new-notebook-tab` | `alt+b` or `alt+shift+n` | `alt+n n` |
| `global` | `new-query-tab` | `alt+n` | `ctrl+t` |
| `global` | `next-connection` |  | `alt+down` |
| `global` | `next-page` | `ctrl+f` | `ctrl+l` |
| `global` | `next-tab` | `]` or `alt+down` | `alt+right` or `]` |
| `global` | `notebook-run-policy` | `alt+o p` | `alt+n p` |
| `global` | `open-sql-file` | `alt+o o` | `ctrl+o` |
| `global` | `previous-connection` | `{` or `alt+left` | `alt+up` or `{` |
| `global` | `previous-tab` | `[` or `alt+up` | `alt+left` or `[` |
| `global` | `refresh-objects` | `f5` | `alt+f5` |
| `global` | `reopen-tab` | `alt+shift+w` | `alt+shift+t` |
| `global` | `reveal-sql` | `alt+e` | `alt+u` |
| `global` | `rollback-transaction` | `ctrl+u` | `alt+t r` |
| `global` | `run-at-cursor` | `ctrl+r` | `f5` or `ctrl+r` |
| `global` | `run-batch` | `alt+r` | `shift+f5` or `alt+r` |
| `global` | `save-query` | `ctrl+p` | `alt+s` |
| `global` | `save-sql-file` | `alt+o s` | `ctrl+s` |
| `global` | `save-sql-file-as` | `alt+o S` | `alt+shift+s` |
| `global` | `show-activity` | `alt+o a` | `alt+d a` |
| `global` | `show-ai-chat` | `ctrl+i` | `alt+a` |
| `global` | `show-connection-info` | `alt+o i` | `alt+d i` |
| `global` | `show-help` | `?` | `?` or `f1` |
| `global` | `show-history` | `ctrl+t` | `alt+h` |
| `global` | `show-notebooks` | `alt+o n` | `alt+n l` |
| `global` | `show-palette` | `ctrl+k` | `ctrl+p` or `ctrl+k` |
| `global` | `show-saved` | `ctrl+q` | `alt+b` |
| `global` | `show-themes` | `alt+o t` | `alt+d t` |
| `global` | `switch-database` | `alt+o d` | `alt+d d` |
| `global` | `toggle-autocommit` | `ctrl+o` | `alt+t a` |
| `global` | `toggle-result` | `alt+d` | `ctrl+j` |
| `global` | `toggle-sidebar` | `alt+s` | `ctrl+b` |
| `global` | `undo-write` | `alt+u` | `alt+t u` |
| `global` | `write-cell-csv` | `alt+o c` | `alt+x l` |
| `global` | `write-notebook-html` | `alt+o h` | `alt+x h` |
| `global` | `write-notebook-json` | `alt+o j` | `alt+x n` |
| `global` | `write-notebook-report` | `alt+o r` | `alt+x r` |
| `grid` | `clear-rewrites` | `c` | `r` |
| `grid` | `copy-menu` | `y` | `c` |
| `grid` | `follow-foreign-key` | `g` | `k` |
| `grid` | `go-to-column` | `a` | `g` |
| `grid` | `insert-row` | `n` | `insert` or `n` |
| `grid` | `move-column-left` | `alt+shift+left` | `<` |
| `grid` | `move-column-right` | `alt+shift+right` | `>` |
| `grid` | `pop-filter` | `u` | `backspace` |
| `grid` | `redo-change` | `ctrl+shift+z` or `Z` | `ctrl+y` or `ctrl+shift+z` |
| `grid` | `toggle-delete` | `d` | `delete` or `d` |
| `plan` | `ai-check-plan` | `i` | `a` |
| `plan` | `copy-plan` | `y` | `c` |
| `definition` | `copy-definition` | `y` | `c` |
| `document` | `clear-rewrites` | `c` | `r` |
| `document` | `copy-path` | `shift+y` | `C` |
| `document` | `copy-value` | `y` | `c` |
| `document` | `pop-filter` | `u` | `backspace` |
| `notebook` | `copy-cell` | `y` | `c` |
| `notebook` | `cursor-down` | `down` or `j` | `down` |
| `notebook` | `cursor-up` | `up` or `k` | `up` |
| `notebook` | `delete-cell` | `d d` | `delete` or `d` |
| `notebook` | `move-cell-down` | `J` | `alt+shift+down` |
| `notebook` | `move-cell-up` | `K` | `alt+shift+up` |
| `notebook` | `name-cell` | `t` | `n` |
| `notebook` | `paste-cell` | `p` | `v` |
| `notebook` | `redo-cell-change` | `Z` | `ctrl+y` or `ctrl+shift+z` |
| `notebook` | `set-cell-kind` | `c` | `k` |
| `notebook` | `undo-cell-change` | `u` | `ctrl+z` |
| `builder` | `cursor-down` | `down` or `j` | `down` |
| `builder` | `cursor-up` | `up` or `k` | `up` |
| `builder` | `drop-row` | `x` | `delete` or `x` |
| `builder` | `next-table` | `right` or `l` | `right` |
| `builder` | `previous-table` | `left` or `h` | `left` |

## Dialog

`[keys.dialog]`

Each card uses only its own actions, so two rows in this table can share a key without a conflict.

`Tab` from the last field of a form, or from a list, moves to the card buttons. `Tab`, `Shift+Tab`, Left and Right move between buttons, and `Enter` or `Space` runs the focused one. A destructive question opens with the focus on cancel.

On the notebooks card, `new-connection`, `edit-connection` and `delete-connection` add, rename and delete a notebook.

The file picker uses the cursor keys of `list`, and `open-directory` and `leave-directory` of `dialog`. It also has fixed keys:

| Key | Action |
| --- | --- |
| Up, Down | Move the cursor |
| PageUp, PageDown | Move one page |
| Home, End | Go to the first or the last row |
| Left, Backspace | Open the parent directory |
| Right | Open the directory under the cursor |
| Enter | Open the directory, or choose the file |
| / | Filter the current directory |
| ~ | Go to the home directory |
| . (period) | Show or hide dotfiles |
| Space | In a folder picker, choose the folder under the cursor |

A folder picker, such as the notebook directory of the settings, has a `✓ use this folder` row at the top.

| Action | Key |
| --- | --- |
| `accept-completion` | `tab` |
| `answer-no` | `n` |
| `answer-yes` | `y` |
| `apply-changes` | `ctrl+y` |
| `apply-step` | `return` |
| `ask-ai-again` | `ctrl+r` |
| `chat-to-notebook` | `ctrl+g` |
| `close` | `escape` |
| `copy-ai-reply` | `ctrl+a` |
| `copy-value` | `ctrl+a` or `y` |
| `delete-connection` | `d` |
| `discard-changes` | `x` |
| `duplicate-connection` | `c` |
| `switch-connection` | `ctrl+n` |
| `edit-cell` | `e` |
| `edit-connection` | `e` |
| `filter-connections` | `/` |
| `fold-row` | `left` |
| `follow-foreign-key` | `g` |
| `follow-table` | `g` |
| `insert-ai-sql` | `ctrl+j` |
| `keep-all-values` | `a` |
| `keep-only-value` | `o` |
| `leave-directory` | `left` |
| `list-models` | `ctrl+t` |
| `list-secondary` | `ctrl+d` |
| `new-ai-chat` | `ctrl+l` |
| `new-connection` | `n` |
| `next-field` | `down` or `tab` |
| `next-row` | `right` |
| `next-table` | `tab` |
| `next-turn` | `ctrl+n` |
| `next-value` | `right` |
| `open-directory` | `right` |
| `open-in-new-tab` | `alt+return` |
| `prettify-json` | `ctrl+f` |
| `previous-field` | `up` |
| `previous-row` | `left` |
| `previous-table` | `shift+tab` |
| `previous-turn` | `ctrl+p` |
| `previous-value` | `left` |
| `replace-in-statement` | `ctrl+r` |
| `reverse-session-sort` | `S` |
| `run-with-values` | `ctrl+r` |
| `save-cell` | `ctrl+s` |
| `save-form` | `ctrl+s` |
| `scroll-back` | `pageup` |
| `scroll-forward` | `pagedown` |
| `scroll-left` | `left` |
| `scroll-right` | `right` |
| `search-settings` | `/` |
| `send-question` | `return` |
| `set-default` | `ctrl+d` |
| `set-empty` | `ctrl+e` |
| `set-null` | `ctrl+l` |
| `show-ai-chats` | `ctrl+o` |
| `sort-sessions` | `s` |
| `step-back` | `escape` |
| `stop-ai-reply` | `ctrl+x` |
| `stop-session` | `x` |
| `test-connection` | `ctrl+t` |
| `toggle-idle-sessions` | `i` |
| `toggle-json-tree` | `ctrl+t` |
| `toggle-statements` | `s` |
| `toggle-value` | `space` |
| `toggle-whole-word` | `alt+w` |
| `unfold-row` | `right` |
| `write-export` | `ctrl+s` |
| `write-newline` | `shift+return` or `alt+return` |

## Editor

`[keys.editor]`

See [editing SQL](usage.md#editing-sql) for search, replacement, completion, and text selection.

| Action | Key |
| --- | --- |
| `caret-down` | `down` or `shift+down` |
| `caret-left` | `left` or `shift+left` |
| `caret-line-end` | `end` or `shift+end` |
| `caret-line-start` | `home` or `shift+home` |
| `caret-page-down` | `pagedown` or `shift+pagedown` |
| `caret-page-up` | `pageup` or `shift+pageup` |
| `caret-right` | `right` or `shift+right` |
| `caret-text-end` | `ctrl+end` or `ctrl+shift+end` |
| `caret-text-start` | `ctrl+home` or `ctrl+shift+home` |
| `caret-up` | `up` or `shift+up` |
| `caret-word-left` | `ctrl+left` or `ctrl+shift+left` |
| `caret-word-right` | `ctrl+right` or `ctrl+shift+right` |
| `comment-lines` | `alt+c` |
| `delete-back` | `backspace` |
| `delete-forward` | `delete` |
| `delete-word-back` | `ctrl+backspace` or `alt+backspace` |
| `delete-word-forward` | `ctrl+delete` or `alt+delete` |
| `find-in-statement` | `alt+f` |
| `format-sql` | `ctrl+d` |
| `indent-lines` | `alt+]` |
| `leave-cell` | `escape` |
| `next-match` | `f3` |
| `next-problem` | `f8` |
| `open-line` | `return` |
| `outdent-lines` | `alt+[` |
| `paste-text` | `ctrl+v` |
| `previous-match` | `shift+f3` |
| `redo-edit` | `ctrl+shift+z` or `alt+z` |
| `replace-match` | `f4` |
| `select-all` | `ctrl+a` |
| `show-completion` | `ctrl+space` |
| `toggle-wrap` | `alt+l` |
| `undo-edit` | `ctrl+z` |

## Global

`[keys.global]`

| Action | Key |
| --- | --- |
| `activate-tab` | `alt+digit` |
| `ai-fix-error` | `ctrl+h` |
| `apply-suggestion` | `alt+a` |
| `begin-transaction` | `ctrl+b` |
| `cancel-query` | `ctrl+x` |
| `close-connection` | `ctrl+w` |
| `close-tab` | `alt+w` |
| `commit-transaction` | `ctrl+l` |
| `explain` | `ctrl+e` |
| `explain-analyze` | `ctrl+y` |
| `export-csv` | `ctrl+s` |
| `export-json` | `ctrl+g` |
| `flip-split-view` | `alt+shift+v` |
| `focus-editor` | `alt+p e` |
| `focus-next-pane` | `tab` |
| `focus-other-side` | `alt+p v` |
| `focus-previous-pane` | `shift+tab` |
| `focus-result` | `alt+p r` |
| `focus-sidebar` | `alt+p s` |
| `go-to-connection` | `ctrl+digit` |
| `move-tab-left` | `alt+shift+up` |
| `move-tab-right` | `alt+shift+down` |
| `move-tab-to-other-side` | `alt+p m` |
| `name-tab` | `alt+t` |
| `new-builder-tab` | `alt+j` |
| `new-notebook-tab` | `alt+b` or `alt+shift+n` |
| `new-query-tab` | `alt+n` |
| `next-connection` | `}` or `alt+right` |
| `next-page` | `ctrl+f` |
| `next-statement` | `'` |
| `next-tab` | `]` or `alt+down` |
| `next-view` | `.` |
| `notebook-run-policy` | `alt+o p` |
| `open-picker` | `ctrl+n` |
| `open-sql-file` | `alt+o o` |
| `previous-connection` | `{` or `alt+left` |
| `previous-statement` | `;` |
| `previous-tab` | `[` or `alt+up` |
| `previous-view` | `,` |
| `refresh-objects` | `f5` |
| `reopen-tab` | `alt+shift+w` |
| `reveal-sql` | `alt+e` |
| `rollback-transaction` | `ctrl+u` |
| `run-at-cursor` | `ctrl+r` |
| `run-batch` | `alt+r` |
| `save-query` | `ctrl+p` |
| `save-sql-file` | `alt+o s` |
| `save-sql-file-as` | `alt+o S` |
| `select-view` | `digit` |
| `send-to-ai` | `alt+i` |
| `show-activity` | `alt+o a` |
| `show-connection-info` | `alt+o i` |
| `switch-database` | `alt+o d` |
| `show-ai-chat` | `ctrl+i` |
| `show-help` | `?` |
| `show-history` | `ctrl+t` |
| `show-notebooks` | `alt+o n` |
| `write-notebook-report` | `alt+o r` |
| `write-notebook-html` | `alt+o h` |
| `write-notebook-json` | `alt+o j` |
| `write-cell-csv` | `alt+o c` |
| `show-palette` | `ctrl+k` |
| `show-saved` | `ctrl+q` |
| `show-themes` | `alt+o t` |
| `toggle-autocommit` | `ctrl+o` |
| `toggle-editor` | `alt+q` |
| `toggle-result` | `alt+d` |
| `toggle-sidebar` | `alt+s` |
| `toggle-split-view` | `alt+v` |
| `undo-write` | `alt+u` |

## Grid

`[keys.grid]`

| Action | Key |
| --- | --- |
| `add-sort-column` | `S` |
| `choose-columns` | `H` |
| `clear-rewrites` | `c` |
| `compare-result` | `=` |
| `copy-csv` | `C c` |
| `copy-inserts` | `C i` |
| `copy-json` | `C j` |
| `copy-markdown` | `C m` |
| `copy-menu` | `y` |
| `count-rows` | `t` |
| `cursor-down` | `down` |
| `cursor-first-row` | `home` |
| `cursor-last-row` | `end` |
| `cursor-left` | `left` |
| `cursor-page-down` | `pagedown` |
| `cursor-page-up` | `pageup` |
| `cursor-right` | `right` |
| `cursor-up` | `up` |
| `discard-changes` | `X` |
| `duplicate-row` | `D` |
| `edit-cell` | `e` |
| `exclude-cell` | `x` |
| `filter-by-cell` | `f` |
| `filter-by-values` | `F` |
| `filter-where` | `w` |
| `follow-foreign-key` | `g` |
| `freeze-columns` | `z` |
| `go-to-column` | `a` |
| `hide-column` | `h` |
| `insert-row` | `n` |
| `move-column-left` | `alt+shift+left` |
| `move-column-right` | `alt+shift+right` |
| `open-menu` | `m` |
| `open-row` | `return` |
| `pin-result` | `P` |
| `pop-filter` | `u` |
| `redo-change` | `ctrl+shift+z` or `Z` |
| `review-changes` | `p` |
| `search-columns` | `/` |
| `sort-column` | `s` |
| `toggle-delete` | `d` |
| `toggle-masking` | `M` |
| `undo-change` | `ctrl+z` |
| `view-cell` | `v` |

## Lists

`[keys.list]`

| Action | Key |
| --- | --- |
| `choose-row` | `return` |
| `cursor-down` | `down` |
| `cursor-first-row` | `home` |
| `cursor-last-row` | `end` |
| `cursor-page-down` | `pagedown` |
| `cursor-page-up` | `pageup` |
| `cursor-up` | `up` |

## Plan

`[keys.plan]`

| Action | Key |
| --- | --- |
| `ai-check-plan` | `i` |
| `copy-plan` | `y` |
| `toggle-raw-plan` | `r` |

## Definition

`[keys.definition]`

| Action | Key |
| --- | --- |
| `copy-definition` | `y` |
| `edit-definition` | `e` |
| `scroll-left` | `left` |
| `scroll-right` | `right` |

## Document

`[keys.document]`

The Tree view shows result values that have fields or elements, such as MongoDB documents and SQL JSON values. See [result views](usage.md#result-views).

| Action | Key |
| --- | --- |
| `clear-rewrites` | `c` |
| `copy-path` | `shift+y` |
| `copy-value` | `y` |
| `count-rows` | `t` |
| `cursor-down` | `down` |
| `cursor-first-row` | `home` |
| `cursor-last-row` | `end` |
| `cursor-page-down` | `pagedown` |
| `cursor-page-up` | `pageup` |
| `cursor-up` | `up` |
| `fold-row` | `left` |
| `open-node` | `return` |
| `pop-filter` | `u` |
| `search-columns` | `/` |
| `unfold-row` | `right` |

## Notebook

`[keys.notebook]`

The cell list takes no text input, so single letters are free for bindings. `Enter` moves the caret into the focused cell, and `Esc` moves the focus back to the list.

| Action | Key |
| --- | --- |
| `add-cell-above` | `a` |
| `add-cell-below` | `b` |
| `copy-cell` | `y` |
| `cursor-down` | `down` or `j` |
| `cursor-first-row` | `home` |
| `cursor-last-row` | `end` |
| `cursor-up` | `up` or `k` |
| `cut-cell` | `x` |
| `delete-cell` | `d d` |
| `edit-cell-source` | `return` |
| `mark-cell` | `space` |
| `move-cell-down` | `J` |
| `move-cell-up` | `K` |
| `name-cell` | `t` |
| `paste-cell` | `p` |
| `redo-cell-change` | `Z` |
| `run-cell` | `r` |
| `run-from-cell` | `R` |
| `run-marked-cells` | `m` |
| `set-cell-kind` | `c` |
| `toggle-cell-output` | `o` |
| `toggle-every-output` | `O` |
| `undo-cell-change` | `u` |

## Builder

`[keys.builder]`

The query builder diagram takes no text input, so single letters are free for bindings.

| Action | Key |
| --- | --- |
| `add-filter` | `w` |
| `add-table` | `t` |
| `cursor-down` | `down` or `j` |
| `cursor-up` | `up` or `k` |
| `drop-row` | `x` |
| `edit-row` | `return` |
| `next-table` | `right` or `l` |
| `pick-column` | `space` |
| `previous-table` | `left` or `h` |
| `send-to-editor` | `e` |

## Tree

`[keys.tree]`

| Action | Key |
| --- | --- |
| `cursor-down` | `down` |
| `cursor-first-row` | `home` |
| `cursor-last-row` | `end` |
| `cursor-page-down` | `pagedown` |
| `cursor-page-up` | `pageup` |
| `cursor-up` | `up` |
| `describe-table` | `i` |
| `filter-tree` | `/` |
| `fold-row` | `left` |
| `object-menu` | `m` |
| `open-in-new-tab` | `alt+return` or `o` |
| `open-node` | `return` |
| `toggle-favourite` | `f` |
| `toggle-system-schemas` | `h` |
| `unfold-row` | `right` |