// Package task runs one server or history command away from the UI loop, and returns the
// outcome as a plain value.
package task

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/masumedb/masume/internal/applog"
	"github.com/masumedb/masume/internal/cfg"
	"github.com/masumedb/masume/internal/core"
	"github.com/masumedb/masume/internal/db"
	"github.com/masumedb/masume/internal/db/engines"
	"github.com/masumedb/masume/internal/format"
	"github.com/masumedb/masume/internal/hist"
	"github.com/masumedb/masume/internal/present"
)

// Server commands run outside the render loop and return messages with connection and tab IDs.

// Connected returns one attempt at opening a connection.
type Connected struct {
	Profile cfg.Profile
	Session db.Session
	// OpenTabSession opens one more session through the same tunnel.
	OpenTabSession func(ctx context.Context) (db.Session, error)
	// OpenDatabase opens a connection to another database of the same server, with the
	// profile and the password of this one.
	OpenDatabase func(database string) (db.SessionSet, error)
	Problem      string
	// What was started to reach the server, which is stopped with the connection.
	PreConnect *cfg.PreConnectHandle
}

// CatalogRead returns a read of the object tree.
type CatalogRead struct {
	Schemas     []string
	Tables      []db.TableRef
	Objects     []db.SchemaObject
	Roles       []db.DbRole
	Problem     string
	PartProblem string
}

// CatalogCached returns the catalog saved by the last read of the profile.
type CatalogCached struct {
	Schemas []string
	Tables  []db.TableRef
	Objects []db.SchemaObject
	Roles   []db.DbRole
}

// TableDetail returns the columns and the keys of one relation.
type TableDetail struct {
	TableID string
	Detail  db.TableDetail
	Problem string
}

// MarksRead returns what the user marked on this profile.
type MarksRead struct {
	Favourites []core.Favourite
	Recent     []core.RecentSchema
}

// ConnectTimeout is how long one attempt at a connection may take.
const ConnectTimeout = 30 * time.Second

// Connect opens one connection, and returns why it could not.
func Connect(adapters engines.Adapters, profile cfg.Profile, password string) Connected {
	// The pre-Connect command and the SSH tunnel open before the driver, and close
	// with the connection.
	dialed, preConnect, err := cfg.StartPreConnect(profile)
	if err != nil {
		applog.Error("%s: connect failed: %s", profile.Name, err.Error())
		return Connected{Profile: profile, Problem: err.Error()}
	}

	ctx, stop := context.WithTimeout(context.Background(), ConnectTimeout)
	defer stop()

	session, err := adapters.Open(ctx, dialed, password)
	if err != nil {
		preConnect.Stop()
		applog.Error("%s: connect failed: %s", profile.Name, db.DescribeError(err))
		return Connected{Profile: profile, Problem: db.DescribeError(err)}
	}
	applog.Info("%s: connected to %s", profile.Name, profile.Engine)
	opener := &tabSessionOpener{
		password: password,
		resolve: func(held string) (string, error) {
			return db.ResolveFreshPassword(dialed, held)
		},
		open: func(ctx context.Context, password string) (db.Session, error) {
			ctx, stop := context.WithTimeout(ctx, ConnectTimeout)
			defer stop()
			sibling, opens := db.FindSiblingOpener(session)
			if !opens {
				return adapters.Open(ctx, dialed, password)
			}
			opened, err := sibling.OpenSibling(ctx, password)
			if err != nil {
				return nil, err
			}
			return adapters.WrapSession(opened, password)
		},
	}
	return Connected{
		Profile: profile, Session: session, OpenTabSession: opener.openTab,
		OpenDatabase: func(database string) (db.SessionSet, error) {
			switched := profile
			switched.Database = database
			return Connect(adapters, switched, opener.readPassword()).BuildSessionSet()
		},
		PreConnect: preConnect,
	}
}

// BuildSessionSet returns the opened session with the parts that close with it, or why the
// connection did not open.
func (connected Connected) BuildSessionSet() (db.SessionSet, error) {
	if connected.Problem != "" {
		return db.SessionSet{}, errors.New(connected.Problem)
	}
	return db.SessionSet{
		Session: connected.Session, OpenTabSession: connected.OpenTabSession,
		OpenDatabase: connected.OpenDatabase, PreConnect: connected.PreConnect,
	}, nil
}

// readPassword returns the password the next session opens with.
func (opener *tabSessionOpener) readPassword() string {
	opener.guard.Lock()
	defer opener.guard.Unlock()
	return opener.password
}

// tabSessionOpener opens the sessions of tabs with the password the connection opened with.
// The password source runs again only after an open failed.
type tabSessionOpener struct {
	guard    sync.Mutex
	password string
	// resolve reads the password source again, and returns the held password where the
	// source needs the user.
	resolve func(held string) (string, error)
	open    func(ctx context.Context, password string) (db.Session, error)
}

// openTab opens the session of one tab. After a failed open, a password source that returns
// another password gets one more open, and that password is kept for the next tabs.
func (opener *tabSessionOpener) openTab(ctx context.Context) (db.Session, error) {
	opener.guard.Lock()
	held := opener.password
	opener.guard.Unlock()

	session, err := opener.open(ctx, held)
	if err == nil {
		return session, nil
	}
	fresh, resolveErr := opener.resolve(held)
	if resolveErr != nil || fresh == held {
		return nil, err
	}
	session, err = opener.open(ctx, fresh)
	if err != nil {
		return nil, err
	}
	opener.guard.Lock()
	opener.password = fresh
	opener.guard.Unlock()
	return session, nil
}

// ReadTimeout is how long a catalog read may take.
const ReadTimeout = 30 * time.Second

// ReadCatalog asks the server what it holds.
func ReadCatalog(session db.CatalogReader) CatalogRead {
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()

	answered := CatalogRead{}
	tables, err := session.ListTables(ctx)
	if err != nil {
		answered.Problem = db.DescribeError(err)
		applog.Warn("catalog read failed: %s", answered.Problem)
		return answered
	}
	answered.Tables = tables
	// The schema list holds the databases and the schemas that hold nothing, which no
	// relation names.
	schemas, schemaErr := session.ListSchemas(ctx)
	answered.Schemas = schemas
	objects, objectErr := session.ListSchemaObjects(ctx)
	roles, roleErr := session.ListRoles(ctx)
	answered.Objects, answered.Roles = objects, roles
	switch {
	case schemaErr != nil:
		answered.PartProblem = db.DescribeError(schemaErr)
	case objectErr != nil:
		answered.PartProblem = db.DescribeError(objectErr)
	case roleErr != nil:
		answered.PartProblem = db.DescribeError(roleErr)
	}
	if answered.PartProblem != "" {
		applog.Warn("catalog read incomplete: %s", answered.PartProblem)
	}
	return answered
}

// ReadTableDetail asks the server for the columns and the keys of one relation.
func ReadTableDetail(session db.CatalogReader, table db.TableRef) TableDetail {
	tableID := present.BuildTableID(table)
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()

	detail, err := session.DescribeTable(ctx, table)
	if err != nil {
		applog.Warn("read of %s.%s failed: %s", table.Schema, table.Name, db.DescribeError(err))
		return TableDetail{TableID: tableID, Problem: db.DescribeError(err)}
	}
	return TableDetail{TableID: tableID, Detail: detail}
}

// ReadBuilderTable asks the server for the columns and the keys of one table of a builder,
// and returns why it could not read them.
func ReadBuilderTable(session db.CatalogReader, ref db.TableRef) (db.TableDetail, string) {
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()

	detail, err := session.DescribeTable(ctx, ref)
	if err != nil {
		return db.TableDetail{}, db.DescribeError(err)
	}
	return detail, ""
}

// DefinitionRead returns the definition of an object of the tree, or the reason it could not
// be read.
type DefinitionRead struct {
	Lines   []string
	Problem string
}

// ReadDefinition reads the definition of a table, a view or another object of the tree.
func ReadDefinition(session db.CatalogReader, node present.TreeNode) DefinitionRead {
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()

	var lines []string
	var err error
	if node.Kind == present.NodeTable {
		lines, err = session.BuildTableDDL(ctx, node.Table)
	} else {
		lines, err = session.BuildObjectDDL(ctx, node.Object)
	}
	answered := DefinitionRead{Lines: lines}
	if err != nil {
		answered.Problem = db.DescribeError(err)
	}
	return answered
}

// ReadCachedCatalog reads the catalog saved by the last read of the profile. A profile with
// no saved catalog returns false.
func ReadCachedCatalog(log *hist.Store, profileName string) (CatalogCached, bool) {
	snapshot, found := log.FindCatalog(profileName)
	if !found {
		return CatalogCached{}, false
	}
	answered := CatalogCached{}
	if json.Unmarshal(snapshot.Schemas, &answered.Schemas) != nil ||
		json.Unmarshal(snapshot.Tables, &answered.Tables) != nil ||
		json.Unmarshal(snapshot.Objects, &answered.Objects) != nil ||
		json.Unmarshal(snapshot.Roles, &answered.Roles) != nil {
		return CatalogCached{}, false
	}
	return answered, true
}

// ReadMarks asks the file what the user marked on this profile.
func ReadMarks(log *hist.Store, profileName string) MarksRead {
	favourites, _ := log.ListFavourites(profileName)
	recent, _ := log.ListRecentSchemas(profileName, core.RecentLimit)
	return MarksRead{Favourites: favourites, Recent: recent}
}

// Diagram returns the tables of an ER diagram, or why it could not be drawn.
type Diagram struct {
	Title   string
	Root    present.DiagramTable
	Related []present.DiagramTable
	Problem string
}

// ReadDiagram asks the server for the relation and the relations a foreign key joins to it.
// Every read is done here, off the frame, because a diagram reads one
// relation per neighbour.
func ReadDiagram(session db.CatalogReader, table db.TableRef, tables []db.TableRef) Diagram {
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()

	answered := Diagram{Title: present.QualifyDiagramTable(table.Schema, table.Name)}
	describe := func(ref db.TableRef) (present.DiagramTable, error) {
		detail, err := session.DescribeTable(ctx, ref)
		if err != nil {
			return present.DiagramTable{}, err
		}
		foreign := map[string]bool{}
		for _, key := range detail.ForeignKeys {
			for _, name := range key.Columns {
				foreign[strings.ToLower(name)] = true
			}
		}
		columns := make([]present.DiagramColumn, 0, len(detail.Columns))
		for _, column := range detail.Columns {
			columns = append(columns, present.DiagramColumn{
				Name: column.Name, Type: column.DataType,
				Primary: column.IsPrimaryKey,
				Foreign: foreign[strings.ToLower(column.Name)],
			})
		}
		return present.DiagramTable{
			Schema: ref.Schema, Name: ref.Name,
			Columns: columns, ForeignKeys: detail.ForeignKeys,
		}, nil
	}

	root, err := describe(table)
	if err != nil {
		answered.Problem = db.DescribeError(err)
		return answered
	}
	// A server that cannot list the keys of every relation still draws the ones this
	// relation points at.
	relationships, _ := session.ListRelationships(ctx)
	neighbours := present.CollectDiagramNeighbours(root, relationships)

	related := []present.DiagramTable{}
	for _, ref := range tables {
		if ref.Kind != db.RelationTable ||
			(ref.Schema == table.Schema && ref.Name == table.Name) ||
			!neighbours[present.QualifyDiagramTable(ref.Schema, ref.Name)] {
			continue
		}
		described, err := describe(ref)
		if err != nil {
			continue
		}
		related = append(related, described)
	}
	answered.Root, answered.Related = root, related
	return answered
}

// RelationCounted is the row count of one table or view of the object menu.
type RelationCounted struct {
	Table    db.TableRef
	Total    int64
	HasTotal bool
	Problem  string
}

// CountRelation counts the rows of a table or a view with the read the composer builds for it.
func CountRelation(session db.Session, table db.TableRef) RelationCounted {
	ctx, stop := context.WithTimeout(context.Background(), ReadTimeout)
	defer stop()
	answered := RelationCounted{Table: table}
	read := session.Composer().ComposeRelationRead(table, core.ReadRewrite{})
	total, counted, err := session.CountRead(ctx, read)
	if err != nil {
		answered.Problem = db.DescribeError(err)
		return answered
	}
	answered.Total, answered.HasTotal = total, counted
	return answered
}

// Describe returns the count as one line: the relation and its rows.
func (counted RelationCounted) Describe() string {
	if !counted.HasTotal {
		return counted.Table.Name + ": this server does not count the rows"
	}
	return counted.Table.Name + ": " + format.FormatRowCount(counted.Total)
}
