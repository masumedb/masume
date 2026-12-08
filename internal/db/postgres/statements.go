package postgres

import (
	"strings"

	"github.com/masumedb/masume/internal/db"
)

// Catalog queries use the engine metadata for excluded system schemas.

// buildSystemSchemaFilter writes the catalog schemas of the engine entry as a list to
// exclude.
func buildSystemSchemaFilter(column string) string {
	named := make([]string, 0, 2)
	for _, schema := range []string{"pg_catalog", "information_schema"} {
		named = append(named, "'"+schema+"'")
	}
	return column + " not in (" + strings.Join(named, ", ") + ")"
}

// buildOwnSchemaFilter writes the schemas the server creates for itself, which have a
// known prefix.
func buildOwnSchemaFilter(column string) string {
	written := make([]string, 0, 2)
	for _, prefix := range []string{"pg_toast", "pg_temp"} {
		written = append(written, column+" not like '"+prefix+"%'")
	}
	return strings.Join(written, "\n     and ")
}

// The schemas of the connected database, including a schema that holds nothing.
var listSchemasSQL = `
  select n.nspname as name
    from pg_namespace n
   where ` + buildSystemSchemaFilter("n.nspname") + `
     and ` + buildOwnSchemaFilter("n.nspname") + `
   order by n.nspname
`

// The databases of the server a session can connect to.
const listDatabasesSQL = `
  select datname as name
    from pg_database
   where datallowconn
     and not datistemplate
   order by datname
`

var listTablesSQL = `
  select n.nspname as schema,
         c.relname  as name,
         c.relkind  as kind,
         c.reltuples::int8 as estimated_rows
    from pg_class c
    join pg_namespace n on n.oid = c.relnamespace
   where c.relkind in ('r', 'p', 'v', 'm')
     and ` + buildSystemSchemaFilter("n.nspname") + `
     and ` + buildOwnSchemaFilter("n.nspname") + `
   order by n.nspname, c.relname
`

const describeColumnsSQL = `
  select a.attname                                      as name,
         format_type(a.atttypid, a.atttypmod)           as data_type,
         not a.attnotnull                               as nullable,
         pg_get_expr(d.adbin, d.adrelid)                as default_value,
         coalesce(pk.is_primary_key, false)             as is_primary_key,
         a.attgenerated <> ''                           as is_generated,
         a.attidentity = 'a'                            as is_identity_always,
         a.attidentity = 'd'                            as is_identity_by_default,
         coalesce((select array_agg(e.enumlabel order by e.enumsortorder)
                     from pg_enum e
                    where e.enumtypid = a.atttypid), '{}')  as choices
    from pg_attribute a
    left join pg_attrdef d
      on d.adrelid = a.attrelid and d.adnum = a.attnum
    left join lateral (
      select true as is_primary_key
        from pg_constraint c
       where c.conrelid = a.attrelid
         and c.contype = 'p'
         and a.attnum = any (c.conkey)
    ) pk on true
   where a.attrelid = $1::regclass
     and a.attnum > 0
     and not a.attisdropped
   order by a.attnum
`

// buildKeyColumnsSQL maps pg_constraint attribute numbers to column names.
func buildKeyColumnsSQL(keyColumn, relationColumn string) string {
	return `(select array_agg(att.attname order by k.ord)
            from unnest(c.` + keyColumn + `) with ordinality k(attnum, ord)
            join pg_attribute att
              on att.attrelid = c.` + relationColumn + ` and att.attnum = k.attnum)`
}

var (
	sourceKeyColumnsSQL = buildKeyColumnsSQL("conkey", "conrelid")
	targetKeyColumnsSQL = buildKeyColumnsSQL("confkey", "confrelid")
)

// deleteRuleSQL converts foreign key delete rule codes to text.
const deleteRuleSQL = `case c.confdeltype
           when 'c' then 'cascade' when 'n' then 'set null' when 'd' then 'set default'
           when 'r' then 'restrict' else 'no action' end`

var describeForeignKeysSQL = `
  select c.conname as name,
         ` + sourceKeyColumnsSQL + ` as columns,
         tn.nspname as target_schema,
         tc.relname as target_table,
         ` + targetKeyColumnsSQL + ` as target_columns,
         ` + deleteRuleSQL + ` as delete_rule
    from pg_constraint c
    join pg_class tc     on tc.oid = c.confrelid
    join pg_namespace tn on tn.oid = tc.relnamespace
   where c.conrelid = $1::regclass
     and c.contype = 'f'
   order by c.conname
`

var listRelationshipsSQL = `
  select c.conname as name,
         sn.nspname as schema,
         sc.relname as table,
         ` + sourceKeyColumnsSQL + ` as columns,
         tn.nspname as target_schema,
         tc.relname as target_table,
         ` + targetKeyColumnsSQL + ` as target_columns,
         ` + deleteRuleSQL + ` as delete_rule
    from pg_constraint c
    join pg_class sc     on sc.oid = c.conrelid
    join pg_namespace sn on sn.oid = sc.relnamespace
    join pg_class tc     on tc.oid = c.confrelid
    join pg_namespace tn on tn.oid = tc.relnamespace
   where c.contype = 'f'
     and ` + buildSystemSchemaFilter("sn.nspname") + `
   order by sn.nspname, sc.relname, c.conname
`

var listTableReferrersSQL = `
  select c.conname as name,
         sn.nspname as schema,
         sc.relname as table,
         ` + sourceKeyColumnsSQL + ` as columns,
         tn.nspname as target_schema,
         tc.relname as target_table,
         ` + targetKeyColumnsSQL + ` as target_columns,
         ` + deleteRuleSQL + ` as delete_rule
    from pg_constraint c
    join pg_class sc     on sc.oid = c.conrelid
    join pg_namespace sn on sn.oid = sc.relnamespace
    join pg_class tc     on tc.oid = c.confrelid
    join pg_namespace tn on tn.oid = tc.relnamespace
   where c.confrelid = $1::regclass
     and c.contype = 'f'
   order by sn.nspname, sc.relname, c.conname
`

var listTableTriggersSQL = `
  select n.nspname as schema,
         tg.tgname as name,
         c.relname as detail,
         tg.oid::text as identity,
         ` + triggerEventsSQL + ` as events
    from pg_trigger tg
    join pg_class c     on c.oid = tg.tgrelid
    join pg_namespace n on n.oid = c.relnamespace
   where tg.tgrelid = $1::regclass
     and not tg.tgisinternal
   order by tg.tgname
`

const listRolesSQL = `
  select r.rolname as name,
         concat_ws(', ',
           case when r.rolsuper then 'superuser' end,
           case when r.rolcreatedb then 'createdb' end,
           case when r.rolcreaterole then 'createrole' end,
           case when r.rolreplication then 'replication' end,
           case when not r.rolcanlogin then 'nologin' end) as detail
    from pg_roles r
   where r.rolname not like 'pg\_%'
   order by r.rolname
`

// triggerEventsSQL decodes trigger event bits. A trigger can handle multiple events.
const triggerEventsSQL = `concat_ws(', ',
           case when tg.tgtype & 4 > 0 then 'insert' end,
           case when tg.tgtype & 8 > 0 then 'delete' end,
           case when tg.tgtype & 16 > 0 then 'update' end,
           case when tg.tgtype & 32 > 0 then 'truncate' end)`

var listSchemaObjectsSQL = `
  select n.nspname as schema,
         p.proname  as name,
         'function' as kind,
         pg_get_function_result(p.oid) as detail,
         p.oid::text as identity,
         '' as events,
         exists (select 1 from pg_depend d
                  where d.classid = 'pg_proc'::regclass and d.objid = p.oid
                    and d.deptype = 'i') as is_dependent
    from pg_proc p
    join pg_namespace n on n.oid = p.pronamespace
   where ` + buildSystemSchemaFilter("n.nspname") + `
     and p.prokind in ('f', 'p')
  union all
  select n.nspname, c.relname, 'sequence', '', c.oid::text, '',
         exists (select 1 from pg_depend d
                  where d.classid = 'pg_class'::regclass and d.objid = c.oid
                    and d.deptype = 'i')
    from pg_class c
    join pg_namespace n on n.oid = c.relnamespace
   where c.relkind = 'S'
     and ` + buildSystemSchemaFilter("n.nspname") + `
  union all
  select n.nspname, t.typname, 'type',
         case t.typtype when 'e' then 'enum' when 'c' then 'composite' when 'd' then 'domain'
              when 'r' then 'range' else 'type' end,
         t.oid::text,
         '',
         false
    from pg_type t
    join pg_namespace n on n.oid = t.typnamespace
   where ` + buildSystemSchemaFilter("n.nspname") + `
     and t.typtype in ('e', 'c', 'd', 'r')
     and not exists (select 1 from pg_class c where c.oid = t.typrelid and c.relkind <> 'c')
  union all
  select n.nspname, tg.tgname, 'trigger', c.relname, tg.oid::text,
         ` + triggerEventsSQL + `,
         false
    from pg_trigger tg
    join pg_class c     on c.oid = tg.tgrelid
    join pg_namespace n on n.oid = c.relnamespace
   where not tg.tgisinternal
     and ` + buildSystemSchemaFilter("n.nspname") + `
  order by 1, 3, 2
`

// A restore can give the sequence of an identity column another name, so its statement finds
// the sequence through the column.
var listSequenceValuesSQL = `
  select n.nspname as schema,
         s.relname as name,
         coalesce(tn.nspname, '') as table_schema,
         coalesce(t.relname, '')  as table_name,
         format('SELECT pg_catalog.setval(%s, %s, %s);',
                case when d.deptype = 'i'
                     then format('pg_catalog.pg_get_serial_sequence(%L, %L)',
                                 quote_ident(tn.nspname) || '.' || quote_ident(t.relname),
                                 a.attname)
                     else quote_literal(quote_ident(n.nspname) || '.' || quote_ident(s.relname))
                end,
                coalesce(q.last_value, q.start_value),
                (q.last_value is not null)::text) as statement
    from pg_sequences q
    join pg_namespace n on n.nspname = q.schemaname
    join pg_class s     on s.relnamespace = n.oid and s.relname = q.sequencename
    left join pg_depend d
      on d.classid = 'pg_class'::regclass and d.objid = s.oid
     and d.refclassid = 'pg_class'::regclass and d.deptype in ('a', 'i')
    left join pg_class t      on t.oid = d.refobjid
    left join pg_namespace tn on tn.oid = t.relnamespace
    left join pg_attribute a  on a.attrelid = d.refobjid and a.attnum = d.refobjsubid
   where s.relkind = 'S'
     and ` + buildSystemSchemaFilter("n.nspname") + `
     and ` + buildOwnSchemaFilter("n.nspname") + `
     and ((n.nspname, s.relname) in (select * from unnest($1::text[], $2::text[]))
          or (d.deptype = 'i'
              and (tn.nspname, t.relname) in (select * from unnest($3::text[], $4::text[]))))
     and has_sequence_privilege(
           quote_ident(q.schemaname) || '.' || quote_ident(q.sequencename), 'SELECT,USAGE')
   order by n.nspname, s.relname
`

const listIndexesSQL = `
  select i.relname          as name,
         idx.indisunique    as is_unique,
         idx.indisprimary   as is_primary,
         pg_get_indexdef(idx.indexrelid) as definition
    from pg_index idx
    join pg_class i on i.oid = idx.indexrelid
   where idx.indrelid = $1::regclass
   order by idx.indisprimary desc, i.relname
`

const listConstraintsSQL = `
  select c.conname as name,
         c.contype as type,
         pg_get_constraintdef(c.oid) as definition
    from pg_constraint c
   where c.conrelid = $1::regclass
     and c.contype <> 'n'
   order by c.contype, c.conname
`

const listActivitySQL = `
  select /*masume:dashboard*/ pid,
         coalesce(usename, '')           as usename,
         coalesce(application_name, '')  as application_name,
         coalesce(host(client_addr), '') as client_addr,
         coalesce(state, '')             as state,
         coalesce((extract(epoch from (now() - query_start)) * 1000)::int8, 0) as duration_ms,
         coalesce(query, '')             as query
    from pg_stat_activity
   where datname = current_database()
     and pid <> pg_backend_pid()
   order by state = 'active' desc, query_start nulls last
`

// Sessions with the "$ internal" application name belong to the server.
const listCockroachActivitySQL = `
  select /*masume:dashboard*/ pg_backend_pid as pid,
         coalesce(user_name, '')        as usename,
         coalesce(application_name, '') as application_name,
         coalesce(client_address, '')   as client_addr,
         lower(coalesce(status, ''))    as state,
         coalesce((extract(epoch from (now() - active_query_start)) * 1000)::int8, 0) as duration_ms,
         coalesce(nullif(active_queries, ''), last_active_query, '') as query
    from crdb_internal.cluster_sessions
   where pg_backend_pid <> pg_backend_pid()
     and status <> 'CLOSED'
     and application_name not like '$ internal%'
   order by status = 'ACTIVE' desc, active_query_start nulls last
`

// The sessions that wait for a lock, and the session that holds the one they wait for.
// pg_blocking_pids answers the holders of one waiter without joining pg_locks to itself.
// The mode reported is the one the holder was granted on the relation the waiter asked for.
// A lock that is not on a relation leaves both the mode and the relation empty.
const listLockWaitsSQL = `
  select /*masume:dashboard*/ waiting.pid                 as blocked_pid,
         coalesce(waiting.query, '') as blocked_query,
         coalesce((extract(epoch from (now() - waiting.state_change)) * 1000)::int8, 0)
                                     as waiting_ms,
         coalesce(held.mode, '')     as mode,
         coalesce(held.relname, '')  as relation,
         holder.pid                  as blocking_pid,
         coalesce(holder.query, '')  as blocking_query,
         coalesce((extract(epoch from (now() - holder.query_start)) * 1000)::int8, 0)
                                     as blocking_ms
    from pg_stat_activity waiting
    cross join lateral unnest(pg_blocking_pids(waiting.pid)) as blocker(pid)
    join pg_stat_activity holder on holder.pid = blocker.pid
    left join lateral (
           select granted_lock.mode, relation.relname
             from pg_locks asked
             join pg_locks granted_lock
               on granted_lock.pid = holder.pid
              and granted_lock.granted
              and granted_lock.relation is not distinct from asked.relation
             left join pg_class relation on relation.oid = asked.relation
            where asked.pid = waiting.pid
              and not asked.granted
            order by asked.relation nulls last
            limit 1
         ) held on true
   where waiting.wait_event_type = 'Lock'
     and waiting.datname = current_database()
   order by waiting.state_change, waiting.pid, holder.pid
`

const listCockroachLockWaitsSQL = `
  select /*masume:dashboard*/ waiting.pg_backend_pid as blocked_pid,
         coalesce(waiting.active_queries, '') as blocked_query,
         coalesce((extract(epoch from asked.duration) * 1000)::int8, 0) as waiting_ms,
         coalesce(held.lock_strength, '') as mode,
         coalesce(held.table_name, '')    as relation,
         holder.pg_backend_pid            as blocking_pid,
         coalesce(nullif(holder.active_queries, ''), holder.last_active_query, '') as blocking_query,
         coalesce((extract(epoch from (now() - holder.active_query_start)) * 1000)::int8, 0)
                                          as blocking_ms
    from crdb_internal.cluster_locks asked
    join crdb_internal.cluster_locks held
      on held.lock_key = asked.lock_key and held.granted and held.txn_id <> asked.txn_id
    join crdb_internal.cluster_sessions waiting on waiting.kv_txn = asked.txn_id::string
    join crdb_internal.cluster_sessions holder on holder.kv_txn = held.txn_id::string
   where not asked.granted
     and asked.database_name = current_database()
   order by asked.duration desc, waiting.pg_backend_pid, holder.pg_backend_pid
`

// Server load includes connection count, connection limit, and start time. The count covers all databases.
const readServerLoadSQL = `
  select /*masume:dashboard*/ (select count(*) from pg_stat_activity)  as connections,
         current_setting('max_connections')::int8 as max_connections,
         pg_postmaster_start_time()               as started_at,
         (select sum(xact_commit + xact_rollback)::int8 from pg_stat_database) as transactions,
         (select sum(temp_files)::int8 from pg_stat_database)            as temp_files,
         (select sum(blks_hit)::int8   from pg_stat_database)            as blocks_hit,
         (select sum(blks_read)::int8  from pg_stat_database)            as blocks_read,
         -- A standby cannot be asked where its own write ahead log stands, so the count
         -- is read on the server that writes one.
         case when pg_is_in_recovery() then null
              else pg_wal_lsn_diff(pg_current_wal_lsn(), '0/0')::int8
         end as wal_bytes,
         -- A standby reports how far behind the server that feeds it is. Any other server
         -- reports the worst of the standbys it feeds, and nothing where it feeds none.
         case when pg_is_in_recovery()
              then extract(epoch from (now() - pg_last_xact_replay_timestamp()))::float8
              else (select extract(epoch from max(replay_lag))::float8 from pg_stat_replication)
         end as replication_lag_s
`

// YugabyteDB has no WAL position, and a read of pg_stat_replication does not return.
const readYugabyteServerLoadSQL = `
  select /*masume:dashboard*/ (select count(*) from pg_stat_activity)  as connections,
         current_setting('max_connections')::int8 as max_connections,
         pg_postmaster_start_time()               as started_at,
         (select sum(xact_commit + xact_rollback)::int8 from pg_stat_database) as transactions,
         (select sum(temp_files)::int8 from pg_stat_database)            as temp_files,
         (select sum(blks_hit)::int8   from pg_stat_database)            as blocks_hit,
         (select sum(blks_read)::int8  from pg_stat_database)            as blocks_read
`

// DashboardMark is the query comment used to exclude dashboard reads from statement statistics.
// PostgreSQL groups statements by parse tree. Identical queries with different comments share a statistics row.
const DashboardMark = "masume:dashboard"

// Statement statistics for the current database, sorted by mean execution time.
const listSlowStatementsSQL = `
  select /*masume:dashboard*/ query,
         calls,
         mean_exec_time::float8  as mean_ms,
         total_exec_time::float8 as total_ms,
         rows                    as rows_returned
    from pg_stat_statements
   where dbid = (select oid from pg_database where datname = current_database())
     and calls > 0
     -- The dashboard reads the server every two seconds, so its own reads would fill the
     -- panel it draws. Every one of them carries the mark below and nothing else does,
     -- so a reader's own statement about the statistics is still counted.
     and query not like '%' || $2 || '%' 
   order by mean_exec_time desc
   limit $1
`

// The statements that print the definition of each kind of object Postgres describes
// itself.
var postgresObjectDDL = map[db.SchemaObjectKind]string{
	db.ObjectFunction: "select pg_get_functiondef($1::oid) as ddl",
	db.ObjectTrigger:  "select pg_get_triggerdef($1::oid) as ddl",
	db.ObjectSequence: "select format('CREATE SEQUENCE %s.%s START %s INCREMENT %s;', " +
		"quote_ident(schemaname), quote_ident(sequencename), coalesce(start_value, 1), " +
		"increment_by) as ddl from pg_sequences where schemaname || '.' || sequencename = " +
		"(select n.nspname || '.' || c.relname from pg_class c " +
		"join pg_namespace n on n.oid = c.relnamespace where c.oid = $1::oid)",
	db.ObjectType: readTypeDefinitionSQL,
}

// buildCollateSQL writes the COLLATE clause of a collation that differs from the one of its
// type, and nothing otherwise.
func buildCollateSQL(collation, dataType string) string {
	return `case when ` + collation + ` <> 0 and ` + collation + ` <>
                    (select b.typcollation from pg_type b where b.oid = ` + dataType + `)
               then ' COLLATE ' || ` + buildCollationNameSQL(collation) + ` else '' end`
}

// buildCollationNameSQL writes the qualified name of the collation. CockroachDB has no
// regcollation type.
func buildCollationNameSQL(collation string) string {
	return `(select quote_ident(cn.nspname) || '.' || quote_ident(co.collname)
                  from pg_collation co
                  join pg_namespace cn on cn.oid = co.collnamespace
                 where co.oid = ` + collation + `)`
}

// The definition of an enum, a domain, a composite or a range type.
var readTypeDefinitionSQL = `
  select case t.typtype
         when 'e' then format('CREATE TYPE %s.%s AS ENUM (%s);',
                quote_ident(n.nspname), quote_ident(t.typname),
                (select string_agg(quote_literal(e.enumlabel), ', ' order by e.enumsortorder)
                   from pg_enum e where e.enumtypid = t.oid))
         when 'd' then format('CREATE DOMAIN %s.%s AS %s%s%s%s%s;',
                quote_ident(n.nspname), quote_ident(t.typname),
                format_type(t.typbasetype, t.typtypmod),
                ` + buildCollateSQL("t.typcollation", "t.typbasetype") + `,
                case when t.typdefault is not null then ' DEFAULT ' || t.typdefault else '' end,
                case when t.typnotnull then ' NOT NULL' else '' end,
                coalesce((select string_agg(' CONSTRAINT ' || quote_ident(c.conname) || ' ' ||
                                            pg_get_constraintdef(c.oid), '' order by c.conname)
                            from pg_constraint c
                           where c.contypid = t.oid and c.contype = 'c'), ''))
         when 'c' then format('CREATE TYPE %s.%s AS (%s);',
                quote_ident(n.nspname), quote_ident(t.typname),
                (select string_agg(quote_ident(a.attname) || ' ' ||
                                   format_type(a.atttypid, a.atttypmod) ||
                                   ` + buildCollateSQL("a.attcollation", "a.atttypid") + `,
                                   ', ' order by a.attnum)
                   from pg_attribute a
                  where a.attrelid = t.typrelid and a.attnum > 0 and not a.attisdropped))
         when 'r' then format('CREATE TYPE %s.%s AS RANGE (SUBTYPE = %s%s%s%s%s);',
                quote_ident(n.nspname), quote_ident(t.typname),
                format_type(r.rngsubtype, null),
                case when r.rngsubopc <> (select o.oid from pg_opclass o
                                            join pg_am m on m.oid = o.opcmethod
                                           where m.amname = 'btree' and o.opcdefault
                                             and o.opcintype = r.rngsubtype)
                     then ', SUBTYPE_OPCLASS = ' ||
                          (select quote_ident(on_.nspname) || '.' || quote_ident(o.opcname)
                             from pg_opclass o
                             join pg_namespace on_ on on_.oid = o.opcnamespace
                            where o.oid = r.rngsubopc)
                     else '' end,
                case when r.rngcollation <> 0
                     then ', COLLATION = ' || ` + buildCollationNameSQL("r.rngcollation") + `
                     else '' end,
                case when r.rngcanonical <> 0
                     then ', CANONICAL = ' || r.rngcanonical::regproc::text else '' end,
                case when r.rngsubdiff <> 0
                     then ', SUBTYPE_DIFF = ' || r.rngsubdiff::regproc::text else '' end)
         end as ddl
    from pg_type t
    join pg_namespace n on n.oid = t.typnamespace
    left join pg_range r on r.rngtypid = t.oid
   where t.oid = $1::oid
`

const readViewDefinitionSQL = `
  select pg_get_viewdef($1::regclass, true) as definition
`

// CockroachDB strips comments from the recorded statements, so its dashboard reads are matched
// by the crdb_internal tables they read.
const listCockroachSlowStatementsSQL = `
  select /*masume:dashboard*/ query,
         sum(calls)::int8                         as calls,
         (sum(total_s) / sum(calls)::float8 * 1000) as mean_ms,
         (sum(total_s) * 1000)::float8            as total_ms,
         sum(rows_returned)::int8                 as rows_returned
    from (select query,
                 (statistics->'statistics'->>'cnt')::int8 as calls,
                 (statistics->'statistics'->'svcLat'->>'mean')::float8
                   * (statistics->'statistics'->>'cnt')::float8 as total_s,
                 (statistics->'statistics'->'numRows'->>'mean')::float8
                   * (statistics->'statistics'->>'cnt')::float8 as rows_returned
            from crdb_internal.statement_statistics
           where database = current_database()
             and app_name not like '$ internal%'
             and query not like '%crdb_internal%'
             and query not like '%' || $2 || '%') as aggregated
   group by query
  having sum(calls) > 0
   order by mean_ms desc
   limit $1
`
