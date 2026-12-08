# User guide

This guide covers the interactive terminal client. The [key reference](keys.md) lists every default binding and its focus scope.

## First connection

`masume` opens the connection picker. Up and Down select a profile, and Enter connects.

A profile with a `group` is listed under a group header. `group = "work/shop"` puts it in the `shop` group inside `work`. Each level lists its profiles first, then its groups by name. Enter or Left folds a group, and Enter or Right unfolds it. A folded group shows its profile count. Left on a profile moves to its group. See [profiles](configuration.md#profiles).

The filter field is above the list, and `/` focuses it. The filter matches the name, group, environment, engine, and target. A filter shows every group unfolded. Up, Down, and Enter still work while the field has focus. Esc leaves the field and keeps the filter. `Ctrl+U` clears the field.

`n` opens a new connection form. `e` edits the selected profile. `c` opens the form on a copy of the selected profile, named `<name>-copy`, `<name>-copy2` and so on, and saving it adds a new profile to the user configuration file. In the form, `Ctrl+T` tests the connection and `Ctrl+S` saves the profile. In a text field, `Ctrl+A` or Home goes to the start of the line, and `Ctrl+E` or End to the end. The `ssh tunnel` toggle shows the SSH fields. See [SSH tunnel](configuration.md#ssh-tunnel). The `tls files` toggle shows the certificate fields, and `Enter` on a file path field opens a file picker. The line under the fields shows what the selected `auth`, `sslmode` or `confirm` value does. See [Certificate files](configuration.md#certificate-files).

An explicit target or `$DATABASE_URL` opens a connection directly. See [connection targets](#connection-targets), [container detection](#databases-in-a-container), and [passwords](configuration.md#passwords).

A connection without restored tabs starts with an empty query tab, and focus moves to the explorer. `Tab` and `Shift+Tab` move between visible panes. `Alt+P s` focuses the tree, `Alt+P e` the editor, and `Alt+P r` the result pane.

The tree shows every schema on the server, including empty schemas. A MySQL-family or ClickHouse profile with a `database` shows only that database. A MySQL-family profile without one shows every database on the server. See [profiles](configuration.md#profiles).

In the tree, the arrow keys move, expand, and collapse nodes. `Enter` on a table opens its rows, or switches to its open tab. A table tab shows only the result. `o` opens another tab for that table. `i` opens the Columns view. `Enter` on a column inserts its qualified name into a query editor.

`/` filters the tree. While typing, the cursor is on the first matching table, object, column or role, and Up and Down move it. Enter keeps the filter and opens the table or object under the cursor. Tab leaves the field and keeps the filter. Esc clears the active filter entry. A filter started inside a schema searches only that schema. `f` toggles a favourite. `h` toggles system schemas. `F5` refreshes the catalog. At connect, the explorer shows the catalog of the last connection to the profile until the new read ends.

`m` opens the object menu, with SQL templates, table changes, imports, and an ER diagram. A SQL template goes into the editor and does not run. The entries depend on the object and the engine. On a table, `Show DDL` opens the table tab on the DDL view, `Copy name` copies the table name, and `Count rows` counts the rows on the server and shows the count in the status bar.

`Duplicate table…` asks for the name of the copy, `<table>_copy` by default, and writes the statements that create it in the same schema with every row:

| Engine | Statements |
| --- | --- |
| PostgreSQL family | `create table … (like … including all)`, then `insert into … select * from …` |
| Redshift | `create table … (like … including defaults)`, then `insert into … select * from …` |
| MySQL family | `create table … like …`, then `insert into … select * from …` |
| SQLite, Turso | `create table … as select * from …`; keys, indexes and constraints are not copied |
| SQL Server, Azure SQL | `select * into … from …`; keys, indexes and constraints are not copied |
| ClickHouse | `create table … as …`, then `insert into … select * from …` |

Cassandra, ScyllaDB and the document and key-value engines have no table copy.

## Connection targets

A URL, a keyword connection string, or an existing SQLite file opens a connection without a saved profile. `--profile NAME` opens a user or project profile instead. A connection argument and `--profile` cannot be combined. With neither, masume opens `$DATABASE_URL`.

```sh
masume 'postgres://reader@db.internal:5432/shop?sslmode=verify-full'
masume "host=db.internal port=5432 dbname=shop user=reader sslmode=require"
masume ./notes.db
masume --profile shop-prod
```

| Form | Accepted values |
| --- | --- |
| A URL | A scheme from the URL scheme column of [data tools](engines.md#data-tools) |
| A connection string | `key=value` pairs: `engine`, `host`, `hostaddr`, `port`, `dbname`, `database`, `user`, `password`, `sslmode`, `sslrootcert`, `sslcert`, `sslkey`. The default engine is `postgres` |
| A file path | A SQLite path ending in `.db`, `.db3`, `.sqlite` or `.sqlite3`. A file with another extension must have a SQLite header. `:memory:` is also accepted |

A URL without a database uses the user name on PostgreSQL-family engines, database `0` on Redis, and `admin` on MongoDB. A MySQL-family URL without a database connects to the server with no database selected. Every other engine needs the database in the URL. A URL without a host uses `127.0.0.1`.

Connection strings accept single-quoted values and backslash escapes inside quotes. `engine` takes the profile engine names. Any other key is a driver option.

A URL can carry credentials, a host and port, a database, `sslmode` (also spelled `ssl-mode` or `sslMode`), the certificate files `sslrootcert`, `sslcert`, and `sslkey`, and on MongoDB `directConnection`, `authSource`, and `replicaSet`. Every other query key is a driver option. See [driver options](configuration.md#driver-options). A `mongodb+srv` URL sets `srv = true`, takes no port, and defaults to `sslmode = "verify-full"`.

On the PostgreSQL and MongoDB families, a URL can carry several hosts joined by commas, such as `postgres://ada@db1:5432,db2:5432/shop?target_session_attrs=read-write`. A connection string takes `host=db1,db2` with one port, or one port per host. The hosts after the first one are `other_hosts`.

`rediss://` connects with TLS and verifies the certificate. Other settings take the defaults of a new connection, such as `env = "dev"`, `mode = "write"`, and `page_size = 200`.

The client prompts for a missing password when the engine and the user need one. SQLite, and MongoDB without a user, need no password. The connection stays in memory until it is saved. The picker lists it under the database name or file name, with a numeric suffix for a duplicate name.

## Databases in a container

```sh
masume --detect
```

`--detect` lists running containers with `docker`, or with `podman` if Docker is not installed, and the pods of the current `kubectl` context. Detected databases appear before saved profiles in the connection picker. Detection does not write the configuration file.

A container appears when both are true:

- The image name contains a supported database name: `postgres`, `postgis`, `pgvector`, `timescale`, `supabase`, `cockroach`, `mysql`, `percona`, `mariadb`, `tidb`, `redis`, `valkey`, or `mongo`. Detection checks the image name only, not the parent image. `supabase/postgres` is Supabase.
- The container publishes the database port.

Detection reads the user, database, and password from container environment variables:

| Engine | Variables |
| --- | --- |
| PostgreSQL | `POSTGRES_USER`, `POSTGRES_DB`, `POSTGRES_PASSWORD` |
| MySQL | `MYSQL_USER`, `MYSQL_PASSWORD`, `MYSQL_DATABASE`, `MYSQL_ROOT_PASSWORD` |
| MariaDB | The MySQL names with a `MARIADB_` prefix, with MySQL variables as fallbacks |
| MongoDB | `MONGO_INITDB_ROOT_USERNAME`, `MONGO_INITDB_ROOT_PASSWORD`, `MONGO_INITDB_DATABASE` |
| Redis | `REDIS_PASSWORD` |
| CockroachDB | `COCKROACH_USER`, `COCKROACH_PASSWORD`, `COCKROACH_DATABASE` |

A missing variable takes its default. A PostgreSQL container with only `POSTGRES_DB` set uses the `postgres` user.

Detected connections use `env = "dev"` and `mode = "write"`. Hosted-service images such as `supabase/postgres` use `sslmode = "prefer"` instead of the engine default `require`.

`--detect` also lists the pods of the current `kubectl` context, in every namespace, when `kubectl` is on the PATH. A running pod appears when the image of one of its containers matches the rules above. The port of the database is the default port of the engine where the container declares it or declares no port, and the first declared port otherwise.

A detected pod connects through `kubectl port-forward` to a free port on this machine, as the [connection command](configuration.md#connection-command) of the profile. The user, the database, and the password come from the environment of the container, including values read from a Secret or a ConfigMap with `valueFrom` or `envFrom`. A password from a Secret becomes a `password_command` that reads the Secret, so it also works in a saved profile. Detected pods use the same settings as containers: `env = "dev"` and `mode = "write"`.

`--detect` exits with code 1 if neither container tool nor a `kubectl` context is found, if detection fails, or if no supported database is found. `--detect` cannot be combined with a target or `--profile`. An explicit target or profile takes priority over `$DATABASE_URL`.

## Temporary connections

A command-line or detected connection is temporary. On exit, masume asks whether to save each temporary connection that was opened:

```
┌─ save connection ─────────────────────────────┐
│ Write "shop" to the config file?              │
│                                               │
│ shop  postgres@db.internal:5432/shop          │
│                                               │
│ The password goes into the keyring, not the   │
│ file.                                         │
│                                               │
│ y save and quit · n quit without saving       │
└───────────────────────────────────────────────┘
```

`y` saves the connections and exits. `n` exits without saving. `Esc` returns to the client. masume does not ask about saved profiles, project profiles, or connections that were not opened.

The password line appears only when the password is in memory. Saving stores that password in the keyring and sets `auth = "keyring"`. Without a keyring, masume saves `auth = "prompt"` and does not store the password.

`Ctrl+N`, then `e`, opens the selected connection in the form, and `Ctrl+S` saves it as a profile. The exit prompt then skips it. Setting `auth = "prompt"` does not clear a password already in memory, and saving can still store that password in the keyring.

On a save error, the client stays open and shows the reason.

## Switching databases

`Alt+O d` lists the databases on the server of the connection, with the current database marked. The connection menu and the palette row `Switch database` open the same list.

Enter on a database opens a session to it on the same server, with the profile, password and access mode of the connection, and closes the old session. A read-only profile stays read-only. The SSH tunnel and the pre-connect command start again for the new session.

After a switch, the explorer and completion read the catalog of the new database. Open tabs keep their text and results and run nothing. The undo of the last write is dropped. The title bar shows the current database. The `database` of the profile does not change, and the next connection opens it again. A catalog read on another database is not saved for the next connection.

A switch is refused while a statement, write, export, import or dump runs, and while a tab has staged changes or an open transaction.

| Engine | Databases listed |
| --- | --- |
| PostgreSQL family | Databases that accept connections, without templates |
| MySQL family | Every database except `mysql`, `information_schema`, `performance_schema` and `sys`. `All databases` switches to a connection with no database |
| SQL Server, Azure SQL | Online databases the login can open |
| ClickHouse | Every database except `system` and `information_schema` |
| MongoDB, DocumentDB | Every database the user can list |

PlanetScale, SQLite, Turso, Redis, Cassandra and ScyllaDB have no database switch.

## Editing SQL

`Alt+N` opens a new query tab with editor focus. On a table tab, `Alt+E` opens the SQL of the table read in a new query tab. In a query tab, `Alt+E` writes the grid sort and server filters into the SQL.

`Alt+Q` shows or hides the query editor of a query tab or a table tab. A query tab opens with the editor shown, and a table tab opens with it hidden. The result takes the height of a hidden editor. Hiding the editor shows the result pane where `Alt+D` hid it. The editor of a table tab holds the read of the table. Each tab keeps its editor state, and the state is restored with the tabs.

`Ctrl+V` and the terminal paste command both paste the system clipboard.

Completion opens while typing, and `Ctrl+Space` opens it for the word under the caret. Up and Down select a candidate, and Tab accepts it. The accepted candidate replaces the whole word under the caret, including the part after the caret. Enter always inserts a newline, even with completion open. Esc closes completion. Without completion, Tab changes panes.

Completion lists the columns of the statement at the caret, the columns of the result on screen, and the catalog relations, routines and schemas. A term matches a candidate at its start or anywhere inside it. A term of three or more letters with the same first letter also matches by its letters in order: `plat` matches `placed_at`.

Shift with a movement key extends the selection. `Ctrl+A` selects all editor text. `Ctrl+C` copies and keeps the selection. A second `Ctrl+C` quits, after a confirmation for staged changes and open transactions. With a transaction open, the confirmation offers `Ctrl+L` to commit and quit, or a rollback and quit. The commit on quit has a time limit of 30 seconds. `Ctrl+D` formats SQL and keeps the caret on the same token. `Alt+C` toggles line comments. `Alt+[` or `Alt+]` changes indentation. `Alt+L` wraps long lines, or scrolls them again. While lines wrap, Up and Down move one screen row.

`Alt+F` opens Find. Enter applies the search. The row under the field shows the match count as the term is typed. `Alt+W` matches whole words only. `F3` and `Shift+F3` select the next or previous match. The search matches plain substrings, including matches inside longer names.

To replace, type the search term in Find and press `Ctrl+R`. `Ctrl+R` with no search term opens Find. Then type the replacement and press Enter. Enter replaces every match, and one editor undo reverses the whole replacement. `F4` replaces one match and selects the next one.

Search and replacement cover the whole editor buffer, including other statements, comments, and strings. A lowercase term matches either case. A term with a capital letter matches that case only. If lowercasing changes the byte length of the text, matching uses the original case.

`F8` moves to the next reported SQL error. Editor undo is `Ctrl+Z`. Redo is `Ctrl+Shift+Z` or `Alt+Z`.

When a failed statement has an unknown table or column name that is close to a catalog name, the error shows `did you mean NAME?`. `Alt+A` writes that name over the unknown name in the editor.

The result pane of a failed run shows the failed statement under the error. `Enter` in the result pane selects that statement in the editor. `y` copies the error text. Up, Down, PageUp, PageDown and Home scroll a long error.

## Running SQL

`Ctrl+R` runs the selected text. With no selection, it runs the statement at the caret. A selection can contain several statements. `Alt+R` runs the entire buffer. On a table tab, either key reads the table again.

Statements run in order, each with its own result. The first failure stops the batch, and later statements do not run. A batch is not atomic. Without a transaction, writes before the failure stay.

After a run from the editor, the result pane has focus. Outside text entry, `;` and `'` select the previous and next statement result. A click on the numbered result strip also selects a result.

Named parameters such as `:customer_id` open a form before the run, with one field per parameter. A field reads `null`, `true`, `false`, a number, or a JSON array or object as that value, and anything else as text. Tab, Shift+Tab, Up and Down move between the fields. `Ctrl+J` switches between the fields and one JSON object. Enter or `Ctrl+R` submits the values, and Esc cancels. Each statement with parameters has its own form, and no statement runs until every form is complete.

masume reports its state to the terminal with the Program Status Protocol (OSC 7501), and a terminal without support ignores it:

| State | When |
| --- | --- |
| `working` | A statement, an export, a dump, a restore, an import, or an AI chat reply runs. A dump, a restore, and an import report their progress |
| `blocked` | A write confirmation, a write plan, or an AI chat statement waits for approval, a parameter form waits for values, or a password prompt is open |
| `done`, `error` | A run or an export ended, until the next key press or click |
| `idle` | Anything else |

Quitting clears the report. Inside tmux this needs `set -g allow-passthrough on`.

A read-only profile rejects writes. Other profiles can confirm writes and show a write plan. Check the SQL and the affected rows before accepting. See [write guards](configuration.md#profiles) and [write plans](configuration.md#write-plans).

`Ctrl+X` cancels the running query of the active tab, a running grid write, a running begin, commit or rollback, and a running export. The status bar shows `running` and the operation while it runs. Cancellation depends on the engine. Amazon DocumentDB, Cassandra, PlanetScale, Redis, and Turso cannot cancel a statement. On these engines the key is hidden, and the run spinner has the note `this engine cannot stop a running statement`. `Ctrl+C` copies or quits.

## Transactions

Each tab has its own database session and its own transaction. A tab opens its session in the background when it is created or first shown. With autocommit on, a table tab reads its first rows on the session of the connection while its own session opens. A tab closes its session when the tab closes. A statement in one tab does not wait for a statement in another tab. The explorer, the dashboard, imports, dumps, data search, schema compare, and the AI chat run on the session of the connection. The explorer and completion do not show an object that a tab creates in an open transaction until that transaction commits.

The PostgreSQL family except Redshift, the MySQL family, the SQL Server family, SQLite on a file, Turso, and ClickHouse open a session per tab. Redshift, SQLite `:memory:`, MongoDB, Amazon DocumentDB, Redis, Cassandra, and ScyllaDB run every tab on one session. The profile setting `tab_sessions = false` runs every tab on one session.

Transaction commands apply to the active tab. They need an engine with transaction support.

| Command | Key |
| --- | --- |
| Begin a transaction | `Ctrl+B` |
| Commit the transaction | `Ctrl+L` |
| Roll back the transaction | `Ctrl+U` |
| Toggle autocommit for every tab of this connection | `Ctrl+O` |

Begin a transaction before statements that must stay uncommitted. With autocommit off, masume begins a transaction before a run when none is active, and leaves it open until an explicit commit or rollback. The profile setting `autocommit = false` starts the connection in this mode.

Autocommit off applies to editor queries, table reads, grid writes, undo, whole-query export, and AI chat `run_query`. Imports manage their own transactions and reject an open transaction. Catalog reads and other AI chat tools do not begin a transaction. Headless and MCP runs handle transactions separately.

Changing autocommit neither commits nor rolls back an open transaction. Engine restrictions still apply, including statements that commit implicitly.

## Result views

The result strip lists the views. Outside text entry, `1` through `9` select a view by position, and comma and period select the previous and next view. View positions depend on the tab, result, and engine.

Table tabs show Data, Columns, Indexes, Constraints, DDL, and Plan where supported. Query results show Data, Fields, and Plan where supported. Fields lists the type of each result column, and for a column the catalog places, its table, whether it takes NULL, and its primary or foreign key. The title of a result that takes grid edits shows `editable`. A statement without result columns shows Statistics, including affected rows and execution time.

Tree appears when a result contains documents or structured values. Left and Right collapse and expand nodes. Enter opens a node. `y` copies the value. `Shift+Y` copies its path. `/`, `u`, and `c` search and reset as in the grid.

In Data, the arrow keys move between cells. `v` opens the full cell value. Enter opens the full row. `g` follows a foreign key. `a` opens the list of the result columns with their types. Typing filters the list, and Enter moves to the column. `z` freezes or unfreezes the current column at the left. `Alt+Shift+Left` and `Alt+Shift+Right` move the current column.

A binary value longer than 32 bytes shows its first 32 bytes in hex and its size, as in `\x89504e47… (4.2MB)`. The cell viewer, the row viewer, copies, and exports use the whole value.

Foreign-key navigation filters by the selected column only. For a composite foreign key, add filters for the other key columns.

Masking hides the values in columns with sensitive names. `M` toggles masking, in the grid only. Cell viewers, row viewers, document trees, structured copies, and exports show the original values.

## Result compare

In the grid, `P` pins the result. On another result, `=` adds the Compare view: the rows that differ from the pinned result. The other result can be a later run of the same query, another tab, or another notebook cell. The pinned result stays until the next `P`, on every connection.

Compare is meant for two versions of one result, such as a query before and after a change of the data or of the statement. The first line names both results, their row counts, and the match: by the primary key where both results are reads of one table with the same key, and by whole rows otherwise. Only columns in both results are compared. Where the columns differ, a second line lists the columns of each side that were left out. Results with no column in common are not compared. The last line counts the added, removed, changed, and same rows. A changed row shows `old → new` in each changed cell. Only loaded rows are compared; `loaded rows only` marks a result with more rows on the server.

## Data search

In the explorer, select a schema, press `m`, and choose Search data. The text is looked for in every column of every table of the schema, as text and in any case. `%` matches any text and `_` any one character. Columns of a type the server cannot compare are skipped.

The menu lists each table with matched rows, the count of rows read, and the columns that hold the text. A table reads at most 100 matched rows, and `100+` marks a table with more. Enter opens the table in a new tab, with a `where` filter that reads the matched rows. The status line counts the tables searched, and names a table the server refused to search.

Data search works on the PostgreSQL and MySQL families, SQL Server, SQLite, ClickHouse, and MongoDB. Each table is read in full. On MongoDB, the search reads the string and array fields of the sampled documents of each collection with a case-insensitive `$regex`, and Enter opens the collection with that `find` filter.

## Sorting and filters

A server sort or filter runs the read again. A screen filter only hides loaded rows. Neither changes the editor text. `Alt+E` writes the server sort and filters into the SQL.

| Key | Operation |
| --- | --- |
| `s` | Sort by the current column; repeat to change direction |
| `S` | Add or change a column in the multi-column sort |
| `f` | Add a server filter equal to the current cell |
| `x` | Add a server filter excluding the current cell |
| `w` | Enter a raw server predicate, replacing the previous one |
| `u` | Remove the last server filter and rerun |
| `F` | Pick the current-column values to keep on screen |
| `/` | Search loaded rows on screen |
| `c` | Clear the sort, all server filters, and all screen filters, then rerun |

`f` and `x` add filters to a stack. `w` keeps those cell filters and replaces the raw predicate. An empty `w` entry removes the raw predicate. `u` removes only the last server filter and keeps the sort. Its rerun also clears screen filters. With no server filters, `u` does nothing. `c` does not remove clauses written in the SQL.

A server filter applies to the whole statement, not only to the fetched rows. A `LIMIT` in the SQL applies after the filter, so the grid can show rows that the unfiltered statement does not return.

In the `F` card, Space toggles a value. `o` keeps only the selected value, and `a` keeps all listed values. `/` filters the values, and Esc clears the filter. Enter applies the selection. Counts cover loaded rows before screen filtering. An empty `/` entry clears the screen search.

Sorting, server filtering, and rerunning discard staged grid edits, after a confirmation. Answering No keeps the edits and the rows. The status bar shows the discarded changes. These operations also clear screen filters.

## Loading rows

`page_size` is the rows per page. The default is 200. Moving or scrolling near the last loaded row fetches more rows. A statement that cannot be paged, such as `PRAGMA`, `SHOW`, `EXEC` or `CALL`, reads up to 10,000 rows at once. The footer shows the loaded rows, the total rows when known, and the rows shown after screen filtering.

An active screen filter turns off automatic paging in both Data and Tree. `Ctrl+F` fetches another page, also under a screen filter. `t` gets a row count from the server where supported. Counting does not load the rows.

## Editing rows

Grid writes need a writable profile, a single identifiable table, loaded column metadata, and a primary key. On a read-only profile, `e`, `d`, `D` and `n` stage nothing and show `this connection is read-only; grid writes need a writable profile`. Updates and deletes need every primary-key column in the result. Joins and other results without a single table cannot be edited. Views, materialized views, and generated columns are not editable through the grid.

| Key | Staged operation |
| --- | --- |
| `e` | Edit the current cell |
| `d` | Mark or unmark the current row for deletion |
| `D` | Duplicate the row without primary-key or generated columns |
| `n` | Enter a new row as JSON |
| `p` | Review staged SQL |
| `X` | Discard all staged changes, after a confirmation |

Shift with an arrow key selects a range of cells, and the status bar shows its size. `d` marks every row of the range for deletion. Esc clears the range.

The cell editor shows choices for known enum and boolean columns. `Ctrl+S` stages the value. `Ctrl+L` stages NULL. `Ctrl+E` stages an empty value. `Ctrl+D` stages DEFAULT. `Ctrl+F` formats JSON in a JSON cell editor. In the card, these keys do not run their global actions.

`Ctrl+T` in the cell viewer or the cell editor shows a JSON object or array as a tree, and `Ctrl+T` again shows the text. The next card opens in the same form. In the tree, `←` `→` fold and unfold, `y` copies the value, and `Y` copies the JSON path. In the cell editor tree, `e` edits the value, `n` adds a value after the selected row, and `d` removes the selected row. `Tab` moves between the name and the value of a member.

A staged new row shows as `+ new` at the end of the grid, and a row with a staged cell edit has `*` in the gutter. `v` shows the staged value of a cell.

Staging does not write to the database. The right side of the status bar shows the staged count and the review key: `● 3 staged · p to review`. In the review card, `Ctrl+Y` applies the changes, `x` discards them, and Esc returns without applying. On a profile with `write_plan`, the write plan opens before the changes are written. A failed apply keeps the staged changes. On an engine without atomic staged writes, masume asks before it applies several changes one by one. A failure can leave earlier changes written.

Staged changes belong to one statement result. Return to that result before applying, or discard the staged changes.

### Undo

| Operation | Effect |
| --- | --- |
| Editor `Ctrl+Z` | Reverses text edits only; redo with `Ctrl+Shift+Z` or `Alt+Z` |
| Grid `Ctrl+Z` | Reverses staged changes only; redo with `Ctrl+Shift+Z` or `Z` |
| Global `Alt+U` | Runs the reverse SQL of a write plan, after a confirmation |

Neither editor undo nor grid undo reverses a database write that ran. `Alt+U` needs a write-plan undo. Imports do not create one. Transaction rollback is separate from all three. See [write plans](configuration.md#write-plans).

## Copy and export

`y` opens the grid copy menu. The formats are cell, row JSON, result CSV, result JSON, result Markdown, result INSERT statements, and column IN clause. `C c`, `C j`, `C m`, and `C i` copy the whole loaded result directly. These sequences start with an uppercase C.

With a range of cells selected, the cell copy copies the range as tab-separated text, one line per row.

Result and column copies include every loaded row, including rows hidden by screen filters. They use the original values, ignore masks, and do not apply staged edits. Copies never fetch more rows. INSERT copies need a table target.

`Ctrl+S` opens CSV file export. `Ctrl+G` opens JSON file export. The format field also offers `ndjson`, one JSON object per line, and `xlsx`, a workbook of one sheet. An xlsx file has a bold header row, numbers and booleans as typed cells, and every other value as text. An integer of 15 digits or more is text. A null is an empty cell. A sheet holds at most 1,048,576 rows and a cell at most 32,767 characters; a larger result stops the export with an error. `parquet` writes one row group per batch, uncompressed, with every column optional. A column of whole numbers is `int64`, of fractions `double`, of booleans `boolean`, and every other column is UTF-8 text, as in a CSV export. The first values of a column set its type, and a later value of another type stops the export with an error. Up and Down move between fields, and Left and Right change choices. Set the path and options, then press `Ctrl+S` to write. Overwriting an existing file needs confirmation.

| Row scope | Behavior |
| --- | --- |
| `loaded so far` | Writes the loaded rows without another server read; the default |
| `every row` | Runs the read again and streams every returned row |

`every row` keeps the executed read, its server filters, sorting, and SQL limits. The second read can return newer data. A statement classified as a write allows `loaded so far` only. Screen filters and masks affect neither scope.

CSV options are delimiter, header, quoting, line endings, NULL text, and formula guarding. The defaults are comma, header on, quoting as needed, LF, empty NULL text, and formula guarding on. CSV clipboard copies use these defaults.

Formula guarding adds an apostrophe before text that starts with `=`, `+`, `-`, `@`, tab, or carriage return. Plain numbers stay unchanged.

Default CSV output cannot tell NULL from empty text. A custom `null as` value changes the NULL output, but import reads empty CSV fields as NULL even with a custom marker. See [Importing files](#importing-files).

Result JSON exports and copies keep JSON nulls and native numbers and booleans. Cell and row-menu copies use display text, and row-menu JSON is not the typed result JSON export.

## Importing files

In the explorer, select a table, press `m`, and choose Import a file. The schema menu imports into a new table. Cassandra and ScyllaDB import into an existing table only. [Data tools](engines.md#data-tools) lists the engines with import. MongoDB and Amazon DocumentDB import documents, as described in [MongoDB import](#mongodb-import). Read-only connections reject imports.

![The import form](../vhs/shots/18-import-form.png)

Select a file. Adjust its format and column mapping, then press `Ctrl+S` for review. `Ctrl+S` or Enter in the review starts the import. Enter on the file row opens the file picker again. Esc returns from the review to the form. During the import, the review shows a progress bar of rows written against rows in the file.

Supported extensions are `.csv`, `.tsv`, `.txt`, `.json`, `.jsonl`, and `.ndjson`.

| Setting | Meaning |
| --- | --- |
| `file` | File path. A leading `~` expands to the home directory |
| `table` | Target table, optionally qualified with a schema |
| `format` | `csv` or `json`. The default comes from the file extension |
| `delimiter` | One CSV delimiter character. The default is a comma, or a tab for `.tsv` |
| `header` | `yes` uses the first CSV row as column names. `no` creates names such as `column_1` |
| `null as` | CSV text for `NULL`, initially `\N`. Empty fields, including quoted empty fields, always become `NULL` |

File columns map to table columns with the same name, ignoring case. Other columns start as `(skip)`. A generated column cannot be a target. A new table starts with every sampled column.

Type inference reads the first 200 rows. The types are `integer`, `number`, `boolean`, `timestamp`, and `text`. Numeric text with leading zeroes stays text. Mixed values use a common type, with text as the fallback.

An import into an existing table casts each value to the type category of the target column. New PostgreSQL tables use `bigint`, `numeric`, `boolean`, `timestamptz`, and `text`. Other engines use their own dialect types.

The review checks the mappings, required columns, field counts, type conversions, and nullability. The row check runs locally. Only the column definitions of an existing table are read from the server. The review counts every rejected row and lists the first 20 errors.

The import skips rows that fail local validation. Accepted rows can still fail on server constraints, permissions, type limits, or triggers.

Imports reject an open transaction. Each import starts a transaction and tries to commit the accepted rows together. A batch has at most 1000 rows, and some engines use smaller batches. A write failure rolls back the transaction, and a rollback error appears on the card.

ClickHouse, Cassandra, and ScyllaDB have no transactions. On these engines the import writes the batches one after another, and Cassandra and ScyllaDB write one `INSERT` per row. After a failure, the rows of the earlier batches stay written. A table that the import created is dropped after a failure.

Rollback depends on engine and table support. MySQL-family DDL can commit implicitly. Nontransactional tables cannot roll back writes. An import that creates a table is not always all-or-nothing.

Imports keep no undo and do not use `write_plan`. The input must be UTF-8: CSV, a JSON array of objects, or newline-delimited JSON objects.

### MongoDB import

On MongoDB, the collection menu imports into the collection, and the database menu imports into a new collection. The file is a JSON array of objects or newline-delimited JSON objects, with the extension `.json`, `.jsonl`, or `.ndjson`. Each object is written whole as one document, in Extended JSON, so `{"$oid": …}` and `{"$date": …}` keep their BSON types. The NDJSON export writes the same format.

The form has two settings: `file` and `collection`. A new collection takes the file name without the extension. The review counts the documents, lists the first 20 documents that are not valid Extended JSON, and shows the `insertMany` of the first 5 documents. The import skips the invalid documents.

An `insertMany` writes at most 1000 documents or 4 MiB of document text. The import uses no transaction. After a failure, the documents of the earlier batches stay written, and the card shows their count.

## Dump and restore

In the explorer, select a schema, press `m`, and choose Dump the schema. The form has the file, the content, and the drop option. Up and Down move between fields, and Left and Right change choices. Enter writes the file. Overwriting an existing file needs confirmation.

| Content | Meaning |
| --- | --- |
| `schema and rows` | Writes the definition of each table and one INSERT per row; the default |
| `schema only` | Writes the definitions and reads no rows |
| `rows only` | Writes the INSERT statements only |

`drop first` writes a `DROP … IF EXISTS` for every object in the dump, in reverse write order.

During a dump, the card shows a progress bar of the tables written, the table being read, and the rows written so far. During a restore, the card counts the statements that ran. Esc stops either one.

A dump contains the types, sequences, and functions of the schema, then its tables and their rows, the views on them, and its triggers. On PostgreSQL the types are enum, domain, composite, and range types, and a dump with rows sets each sequence to its current value with `setval`. Each table comes after the tables that its foreign keys reference. Roles, grants, and owners are not written. Rows are read in batches, and a large table is never held in memory whole. The file is written next to the target, moved over the target at the end, and readable only by its owner.

The table menu dumps one table with the types and sequences it uses, without the other objects and the views of the schema. The dump creates each of those types and sequences only where it is missing, and never drops one.

To run a `.sql` file, select a schema, press `m`, and choose Restore a dump. Pick the file, then press Enter. The statements run on the open connection, one at a time and in file order, like editor statements. With autocommit off, masume opens one transaction and leaves it open for an explicit commit. A failure stops the run, and the card shows the failed statement. With autocommit on, the writes of the earlier statements stay. Restore rejects an open transaction and a read-only connection. Restored statements are not added to the query history.

[Data tools](engines.md#data-tools) lists the engines with dump and restore. `masume dump` and `masume restore` do the same in [headless mode](headless.md#dump-and-restore).

## Schema compare

In the explorer, select a schema, press `m`, and choose Compare with. The card lists the other schemas of the connection, then each other open connection. For another connection, the target is the schema with the same name, or the default schema of that connection. A letter picks the target.

The compare tab lists the differences in tables, views, columns, indexes, and constraints, grouped by table. `+` is only in the target, `-` is only in the source, and `~` is in both with a different definition. A changed item shows the source definition on a `-` line and the target definition on a `+` line. `Ctrl+R` reads both schemas again. `e` opens the ALTER script that changes the source schema to the target in a query tab, and `y` copies it. See [schema compare](headless.md#schema-compare) for what the script holds.

A compare tab with another connection as the target stays empty until that connection is open. The next connect restores the tab. `masume diff` does the same in [headless mode](headless.md#schema-compare).

## Query plans

`Ctrl+E` shows the estimated plan. `Ctrl+Y` shows the analyzed plan where supported. Analysis runs the read to measure it. For a statement classified as a write, masume shows the estimate instead and does not run the write.

In Plan, `r` toggles the raw server plan. `y` copies the raw plan. `i` asks AI to analyze the plan when AI is enabled. See [engine support](engines.md) and [AI chat](ai.md).

## ER diagram

`m` on a table opens the object menu, and `ER diagram` draws the table with its foreign keys. On a table tab, the palette row `ER diagram` does the same. The tables the table refers to are on the right. The tables that refer to it are on the left. A table that refers to itself has a loop on its right side. An arrow points at the referenced column. The lines of keys that end at the same column join into one arrow.

A box shows every column of the table in the middle. A box of a related table shows its first 10 columns and every column a key joins. `…` counts the rest.

`Tab` and `Shift+Tab` focus the next and the previous table. The lines of a focused neighbour are drawn in the accent colour. `Enter` opens the focused table in a tab. `g` draws the diagram of the focused table, and `Esc` goes back to the diagram before it. `y` copies the diagram as text. The arrow keys pan the diagram. A click focuses a box, and a double click opens its table.

## Tabs and history

`Alt+Up` and `Alt+Down` switch tabs. `Alt+1` through `Alt+9` select a tab directly. `Alt+T` names a query tab with a first-line comment, and sets the title of a notebook tab. Table and object tabs keep their object names.

`Alt+W` closes a tab. `Alt+Shift+W` reopens the last closed tab of the session. Closing a tab with staged edits prompts to apply, discard, or cancel. Closing a tab with an open transaction asks first, and rolls the transaction back. The last tab stays open. `Ctrl+W` closes the connection, after a confirmation when there are several tabs, staged changes, or an open transaction.

`Alt+O i` opens the connection details: engine, host or file, database, user, TLS, access mode and autocommit. `Ctrl+N` in the card opens the connection picker.

`Ctrl+N` returns to the connection picker. `Alt+Left` and `Alt+Right` switch open connections. `Ctrl+1` through `Ctrl+9` select an open connection by its number, in the order the connections opened. `Alt+S` toggles the sidebar. `Alt+D` toggles the result pane. On a tab with the editor hidden, the result pane stays shown.

`Ctrl+P` saves the query under a name. On a notebook tab, `Ctrl+P` writes the notebook file. `Ctrl+Q` opens saved queries. `Ctrl+T` opens query history. Typing filters either list. Enter replaces the current query text, and `Alt+Enter` loads the query into a new tab. On a table or object tab, both keys open a query tab. Loading does not run the SQL. `Ctrl+R` loads the selected query and runs it. A long or multi-line statement of the selected entry is shown in full under the list, and history also shows its error.

`Ctrl+D` removes the selected personal saved query. Project queries are edited in the [project file](configuration.md#project-file).

## SQL files

`Alt+O O` opens an SQL file in a new query tab. The tab shows the file name and is bound to that file. A file already open comes forward. `Alt+O S` writes the editor text to the bound file, and asks for a path on a tab without one. `Alt+O Shift+S` asks for a new path and binds the tab to it. The path is typed in a prompt.

A dot on the tab marks text that differs from the file. Closing such a tab asks to save, discard, or keep the tab. The bound path and the unsaved text are restored with the tabs.

`Ctrl+O` in a prompt for a file path opens a file browser in the prompt card. Enter on a file puts its path in the field.

On the next connect, masume restores each tab with its query text or notebook text, caret, sort, and server filters, and the active tab. Results, staged edits, transaction state, screen filters, column widths, and frozen columns are not restored. Restored query tabs do not run. Restored table and object tabs read their data when first shown.

## Split view

`Alt+V` splits the view into two sides. The tab on screen stays on the left side. The right side shows the next tab and takes the focus. A connection with one tab opens a new query tab for the right side. `Alt+V` again closes the split, and the side with the focus fills the view.

Each side shows one tab of any open connection. The keys, the explorer, the tab row, and the status bar apply to the side with the focus. The tab row marks the tab of the other side, and the titles of the other side are muted. While the two sides show two connections, each side shows its connection name before its title.

`Alt+P v` moves the focus to the other side. `Alt+P m`, or Move to the other side in the tab menu, moves the tab with the focus to the other side; a tab already there swaps places with it. A tab dragged from the tab row onto a side shows on that side. `Tab` and `Shift+Tab` step through the explorer, the panes of the left side, and the panes of the right side. Selecting a tab or a connection that the other side shows moves the focus to that side. A new tab opens on the side with the focus.

The menu of a table in the explorer (`m` or a right-click) starts with Open, Open with editor, Open in new tab, and Open in split view. Open with editor opens the table as Open does, with the editor shown above the result. Open in split view shows the table on the other side and moves the focus there. Where the view is not split, it opens the split with the tab on screen on the left.

`Alt+Shift+V` stacks the two sides one over the other, or puts them side by side again. A terminal too narrow for two sides side by side stacks them. A terminal too small for either shows only the side with the focus.

Closing the tab on the other side puts another open tab of the same connection there. Where no other tab is open, and when the connection of a side closes, the split view closes and the other side fills the view. The split view is not restored on the next connect.

## Notebooks

`Alt+B` opens a notebook. `Alt+O n` lists the notebooks of the project and of the user. Opening a notebook runs no cell. See the [notebook guide](notebooks.md) for cell kinds, run policy, the file format, and `masume nb run`.

## Query builder

`Alt+J` opens a query builder tab. The tab draws the tables as boxes, the joins as lines between them, and the SQL below. The builder writes SQL but does not read SQL back.

`t` adds a table from the catalog. Every table after the first is joined, and masume fills in the join condition from the foreign keys of both sides. The join card has the kind (`inner`, `left`, `right`, `full`) and the condition. Two tables with no foreign key between them open the card with an empty condition. A join left without a condition is written as a `cross join`.

Left and Right move between tables. Up and Down move through the columns and then the filters. `Space` adds the column under the cursor to the select list. `Enter` opens the column card, with the aggregate, the result column name, and the sort. A picked column without an aggregate goes into `group by`.

`w` adds a `where` condition, prefilled with the column under the cursor. `Enter` on a filter row edits the filter. `x` removes the table or filter under the cursor. Removing a table also removes every table joined through it.

`Ctrl+R` runs the statement and shows the result in the pane below. `e` copies the statement to a query tab. Later edits in that tab do not change the builder.

The mouse works everywhere the keys do. A click on a column picks it, and a click on the name of a box selects that table. A click on a join, a field, or a filter row opens its card. In a card, a click selects a row, and the `‹ ›` marks step its value.

A builder tab is saved with the other tabs. The next connect restores its tables, joins, filters, and picked columns. The columns of each table are read from the server again.

A diagram wider than the pane scrolls sideways to follow the cursor. A table taller than the pane scrolls vertically with the cursor. The wheel scrolls the pane vertically. `Shift` with the wheel scrolls the diagram sideways, and so do a trackpad and a tilting wheel. The next cursor key scrolls the pane back to the cursor.

The builder writes one flat select. For a subquery, a union, a window function, or a CTE, start in the builder and finish in the editor. MongoDB has no builder.

## Server activity

`Alt+O a` opens Server activity. The dashboard refreshes about every two seconds. It has panels for sessions, load, blocking, and slow statements.

Panels depend on engine support and server permissions. MySQL load values need access to `performance_schema`. MySQL has no slow-statement panel. The PostgreSQL slow-statement panel needs a working `pg_stat_statements` extension, checked at connection time. Slow statements are ordered by mean execution time, highest first, within the current database. Unsupported and failed optional panels are hidden.

The session list keeps the order the server returns. `s` sorts it by the next column: pid, state, time, user@app, statement, then the order of the server again. `S` reverses the sort, and a click on a column name sorts by that column, or reverses it on a second click. Time sorts the longest first. `i` hides the idle sessions, and the summary counts them. A session idle inside a transaction stays listed. The selection stays on its session through every refresh.

`/` filters the sessions by pid, state, user, application and SQL, and Esc clears the filter. A long or multi-line statement of the selected session is shown in full under the list.

Up and Down select a session. Enter replaces the current query text with the SQL of that session. `Alt+Enter` opens the SQL in a new query tab. Neither key runs the SQL. On a non-query tab, Enter also opens a query tab.

`x` cancels the statement of the selected session. `Ctrl+D` terminates the session and its connection. Both ask for confirmation first. Left collapses the optional panels, and Right expands them.

SQL Server cannot cancel one statement of another session, and `x` reports the action as unsupported. `Ctrl+D` runs `KILL`, which ends the session and its transaction.

ClickHouse lists running statements instead of sessions. Both stop actions run `KILL QUERY`, which ends the statement and keeps the connection. The row number is the position in the list, and ClickHouse identifies each statement by a text query ID.

MongoDB lists operations instead of SQL sessions. Both stop actions use `killOp`. Neither action terminates the connection.

## Palette operations

`Ctrl+K` opens the command palette, and `Ctrl+K` again closes it. Type to search, select a command, and press Enter. A command needs its target, such as a result to copy. The recent group lists the last five commands, kept in the history file across sessions.

Palette-only operations are Reload the theme files, Import a VS Code theme, Log, Settings, Open in $EDITOR, AI provider selection, AI agent selection, Ask AI: explain this query, Ask AI: optimize this query, and Ask AI: build a notebook. Config problems appears when the configuration has reports. None of these has a default key.

Open in $EDITOR writes the editor text to a temporary `.sql` file and opens it in `$VISUAL`, or in `$EDITOR` when `$VISUAL` is not set. When the editor exits, the file text replaces the editor text.

`Alt+O t` opens the theme picker. Moving the selection previews a theme. Enter saves the selection. Esc cancels. See [themes](themes.md).

`Ctrl+I` opens AI chat. `Alt+I` fills the chat input with the editor buffer without sending. `Ctrl+H` asks AI for help with an editor error or a failed check at once. Some terminals capture these keys, and the palette has the same commands. See the [AI guide](ai.md) for chat controls, providers, write confirmation, and shared data.

## Settings

The Settings palette command opens the settings screen. No key opens it.

The search field and the sections are on the left, and the rows of the selected section are on the right. Each row shows its description beside its label. Each change is written to the config file at once. The status bar shows `Saved`, or the reason a value was rejected.

| Section | Contents |
| --- | --- |
| AI | AI chat, statement timeout, API providers, ACP agents |
| Appearance | theme, icons, key hints, hide system schemas |
| Keys | key preset, one page of keys per scope |
| MCP | access level, server limits, connections page with the access of each connection |
| Notebooks | notebook directories page |
| Log | level filter, text filter, save to file, log entries |

A row marked `›` opens its own page. On the AI section, `Enter` or `→` on a provider or an agent shows its rows under it, with Use for AI chat, and for an agent, List models and Remove. `/` opens the search field. The search lists the matching rows of every section and page, with the section and page of each row. `Enter` on a result opens its page.

| Key | Context | Action |
| --- | --- | --- |
| `↑` `↓` `Home` `End` | either pane | move between rows |
| `→` | the sections | move to the rows |
| `Tab` | either pane | move to the other pane |
| `Enter` `→` | a row marked `›` | open its page |
| `←` `→` | a row with a list of values | change the value |
| `Enter` | a row with more than four values, or a value longer than 12 characters | open the list of values; Enter or Space picks, a letter jumps, Esc closes |
| `Enter` `Space` | an on/off row | toggle the value |
| `Enter` | a text row | edit and save the value |
| `Enter` | an action row | run the action |
| `Esc` `←` | a page, a pane, the screen | go back one step |
| `Ctrl+T` | an agent page | load the models of the agent |
| `/` | the screen | search the settings |

A key row takes a chord in config-file syntax, such as `ctrl+alt+f`. A comma separates alternative chords, a space separates the presses of a key sequence, and `none` removes the binding. The row opens empty, and an empty row restores the preset chord. A chord that no terminal can send is rejected. A chord bound to two actions in one scope is saved and reported.

A change rewrites only the table of its row. Every line outside that table stays unchanged, including an `api_key`, which the screen never writes. A change applies at once. Providers are built in and cannot be removed.

## Log

The log lists the events of the session, the newest first: connects and disconnects, the start of each run, each statement with its time and row count or its error, failed page reads, row counts and catalog reads, and config problems. The log is in memory, holds the last 1000 entries, and has no passwords and no result rows. The Log palette command opens the Log page of the settings, with a level filter, a text filter, and Save to file. The page reads the log again every 2 seconds.

## Mouse controls

- Scroll the cell list of a notebook with the wheel or the scrollbar at its right. Click a row to move to that cell. Click it again to open the cell.
- Click a pane to focus it. Click a tab, a connection, a statement result, or a view label to select it.
- Click a tree row to select it. Double-click to open it. Click the fold marker to expand or collapse.
- Click a grid cell to select it. Double-click a row to open the row details.
- Click a column header to sort. Shift-click adds the column to the sort. Sorting discards staged edits.
- Drag a column edge to resize the column. Double-click the edge to reset the width.
- Drag a column name to another column to move it. `h` hides the column under the cursor, and `H` opens the list of columns to show.
- Drag the divider between the editor and the result to resize both panes. Either edge works: the bottom of the editor or the top of the result. Click the bottom of the editor without dragging to show or hide the result pane.
- Drag the divider between the explorer and the panes to set the explorer width. Either edge works: the right border of the explorer or the left border of the pane. The explorer is at least 16 columns wide, and the pane beside it at least 32.
- In a split view, click the other side to focus it. The wheel scrolls either side and leaves the focus where it is.
- Drag the divider between the two sides of a split view to resize them. Each side keeps at least 32 columns, or 6 rows when stacked. Double-click the divider to give both sides the same size.
- Drag a scrollbar or turn the wheel to scroll. The wheel does not move the cursor. The next cursor key scrolls back to the cursor.
- A trackpad or a tilting wheel scrolls the grid sideways by columns, and the editor sideways by cells. `Shift` with a plain wheel does the same.
- In the editor, click to place the caret. Double-click selects a word, and triple-click selects a line. Drag to select text.
- Drag over other text on screen to select it. `Ctrl+C` copies the selected text.
- Right-click an object, a cell, a header, a tab, a connection, or the editor for a context menu.
- Middle-click a tab or click its close mark to close the tab. The usual close confirmation applies.
- Drag a tab along the tab row to move it. `Alt+Shift+Up` and `Alt+Shift+Down` move the active tab.
- Drag a tab onto the panes to show it on one side of the split view. The side under the pointer is tinted. With the split view closed, the drop opens it, with the tab on the side it was dropped on. `Alt+P m` moves the active tab to the other side.
- Above the grid, each sort, server filter and screen filter is a chip with `×`. Click a sort or server filter chip to remove it and run the read again. Click the screen filter chip to clear the screen filter.
- In an ER diagram, click a box to focus it. Double-click it to open the table. The wheel scrolls the diagram, and `Shift` with the wheel pans it sideways.
- Click a key hint, a button, or a menu entry to run its action. Release off a button to cancel.
- A key press hides the hover highlight until the mouse moves.
- In kitty, foot or Ghostty the pointer is a hand over buttons, a text cursor over the editor, and resize arrows over dividers. tmux needs `set -g allow-passthrough on`.

## Troubleshooting

- A key types text: check the focus and the [scope rules](keys.md#scopes). A card can bind a different action to the same key.
- A key with a modifier does nothing: check terminal and multiplexer support. Use a listed alternative or the palette, or [rebind the action](keys.md#rebinding).
- Copy and paste do nothing: masume reads and writes the system clipboard with `wl-copy`, `xclip`, `xsel`, `pbcopy` or `clip.exe`. Without any of these, masume falls back to the OSC 52 escape sequence, which needs terminal support. `Ctrl+V` then pastes only text copied inside masume.
- Rows are missing: check screen filters, server filters, SQL limits, and the loaded-row count. `Ctrl+F` fetches another page.
- The client rejects grid editing: check the status message, the primary key, the selected columns, the relation kind, and the profile access mode.
- A connection or the configuration fails: read the error and Config problems in the palette. See [configuration](configuration.md) and [engines](engines.md).
- Symbols or colors are unreadable: set ASCII icons or another [theme](themes.md) in the [interface configuration](configuration.md#interface).
- `the known hosts file PATH is unreadable`: add the SSH server with `ssh-keyscan ssh.example.com >> ~/.ssh/known_hosts`, or set `ssh_known_hosts`. See [SSH tunnel](configuration.md#ssh-tunnel).
- `the ssh key PATH has a passphrase`: set `ssh_key_passphrase_env`, or add the key to the SSH agent with `ssh-add`.
- `the ssh tunnel found no login`: set `ssh_key` or `ssh_password_env`, or start an SSH agent.
- `x509: certificate signed by unknown authority` with `verify-ca` or `verify-full`: set `sslrootcert` to the CA bundle of the server. See [certificate files](configuration.md#certificate-files).
- `cannot read the certificate authority PATH` or `PATH contains no PEM certificate`: check the path and the PEM file in `sslrootcert`.
- `this machine has no keyring masume can use`: on Linux, start a Secret Service provider such as GNOME Keyring or KWallet. Otherwise use `password_env`, `password_command`, or a secret store. See [passwords](configuration.md#passwords).
- `masume mcp: profile "NAME" is not listed under [mcp] profiles`: add the profile to `[mcp] profiles` in the user configuration file. See [MCP server](mcp.md#allowed-profiles).
- An MCP profile shows `unreachable`: the profile needs a password prompt. Set `password_env`, `password_command`, or a secret store, or save the password in the keyring from the client.
- An MCP client does not see a project profile: the server reads the `.masume.toml` of the working directory of the client. See [config files](mcp.md#config-files).
- A behaviour changed after an update: the [releases page](https://github.com/masumedb/masume/releases) lists the changes of each release.
