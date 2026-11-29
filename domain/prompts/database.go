package prompts

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/standards-lab/go-web-sdk"
	"github.com/standards-lab/sqlate"
	"github.com/standards-lab/sqlate/query"

	"github.com/JaimeStill/capstone-bunrei/client"
)

//go:embed statements/*.sql
var files embed.FS

const nameIndex = "uq_prompt_override_name"

type row struct {
	ID           string     `db:"id"`
	Profile      string     `db:"profile"`
	Stage        string     `db:"stage"`
	Name         string     `db:"name"`
	Instructions string     `db:"instructions"`
	Active       bool       `db:"active"`
	Created      time.Time  `db:"created_at"`
	Updated      time.Time  `db:"updated_at"`
	Used         *time.Time `db:"used_at"`
}

func (r row) override() client.PromptOverride {
	return client.PromptOverride{
		ID:           r.ID,
		Profile:      r.Profile,
		Stage:        client.Stage(r.Stage),
		Name:         r.Name,
		Instructions: r.Instructions,
		Active:       r.Active,
		Created:      r.Created,
		Updated:      r.Updated,
		Used:         r.Used,
	}
}

type store struct {
	db         *sqlate.DB
	find       query.Rows[row]
	active     query.Rows[row]
	lockActive query.Rows[row]
	lock       query.Rows[row]
	create     query.Returning[row]
	update     query.Returning[row]
	delete     query.Statement
	markUsed   query.Statement
	deactivate query.Statement
	setActive  query.Returning[row]
	list       query.Projection[row]
}

func newStore(db *sqlate.DB) *store {
	stmts := query.MustCatalog(query.Patterns()).MustCompile(files, "statements", db.Dialect())
	scan := query.Scanner[row]()
	return &store{
		db:         db,
		find:       stmts.Statement("find").Scan(scan),
		active:     stmts.Statement("active").Scan(scan),
		lockActive: stmts.Statement("lock_active").Scan(scan),
		lock:       stmts.Statement("lock").Scan(scan),
		create:     stmts.Statement("create").Returning(scan),
		update:     stmts.Statement("update").Returning(scan),
		delete:     stmts.Statement("delete"),
		markUsed:   stmts.Statement("mark_used"),
		deactivate: stmts.Statement("deactivate_pair"),
		setActive:  stmts.Statement("set_active").Returning(scan),
		list:       stmts.Statement("list").Project(scan),
	}
}

func (s *store) get(ctx context.Context, id string) (row, error) {
	r, err := s.find.One(ctx, s.db, query.Args{"id": id})
	return r, missing(id, err)
}

func (s *store) activeFor(ctx context.Context, profile string, stage client.Stage) (*row, error) {
	r, err := s.active.One(ctx, s.db, query.Args{"profile": profile, "stage": string(stage)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *store) actives(ctx context.Context, profile string, stages []client.Stage) (map[client.Stage]row, error) {
	found := map[client.Stage]row{}
	for _, stage := range stages {
		r, err := s.activeFor(ctx, profile, stage)
		if err != nil {
			return nil, err
		}
		if r != nil {
			found[stage] = *r
		}
	}
	return found, nil
}

func (s *store) use(ctx context.Context, profile string, stages []client.Stage) (map[client.Stage]row, error) {
	for {
		found, err := s.resolveOnce(ctx, profile, stages)
		if !errors.Is(err, sqlate.ErrSerializationFailure) || ctx.Err() != nil {
			return found, err
		}
	}
}

func (s *store) resolveOnce(ctx context.Context, profile string, stages []client.Stage) (map[client.Stage]row, error) {
	return s.db.Transact(ctx, func(tx *sqlate.Tx) (map[client.Stage]row, error) {
		found := map[client.Stage]row{}
		for _, stage := range stages {
			r, err := s.lockActive.One(ctx, tx, query.Args{"profile": profile, "stage": string(stage)})
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if r.Used == nil {
				if _, err := s.markUsed.Exec(ctx, tx, query.Args{"id": r.ID}); err != nil {
					return nil, err
				}
			}
			found[stage] = r
		}
		return found, nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
}

func (s *store) insert(ctx context.Context, o override) (row, error) {
	args := query.Args{
		"id":           uuid.NewV7().String(),
		"profile":      o.Profile,
		"stage":        string(o.Stage),
		"name":         o.Name,
		"instructions": o.Instructions,
	}
	r, _, err := s.create.One(ctx, s.db, args)
	if err != nil {
		return row{}, taken(o, err)
	}
	return r, nil
}

func (s *store) change(ctx context.Context, id string, o override) (row, error) {
	return s.db.Transact(ctx, func(tx *sqlate.Tx) (row, error) {
		if err := s.unused(ctx, tx, id); err != nil {
			return row{}, err
		}
		args := query.Args{
			"id":           id,
			"profile":      o.Profile,
			"stage":        string(o.Stage),
			"name":         o.Name,
			"instructions": o.Instructions,
		}
		r, _, err := s.update.One(ctx, tx, args)
		if err != nil {
			return row{}, taken(o, err)
		}
		return r, nil
	}, nil)
}

func (s *store) remove(ctx context.Context, id string) error {
	_, err := s.db.Transact(ctx, func(tx *sqlate.Tx) (int64, error) {
		if err := s.unused(ctx, tx, id); err != nil {
			return 0, err
		}
		return s.delete.Exec(ctx, tx, query.Args{"id": id})
	}, nil)
	return err
}

func (s *store) unused(ctx context.Context, tx *sqlate.Tx, id string) error {
	r, err := s.lock.One(ctx, tx, query.Args{"id": id})
	if err != nil {
		return missing(id, err)
	}
	if r.Used != nil {
		return fmt.Errorf("%w: %s, used %s", ErrUsed, id, r.Used.Format(time.RFC3339))
	}
	return nil
}

func (s *store) activate(ctx context.Context, id string, served func(row) error) (row, error) {
	for {
		r, err := s.db.Transact(ctx, func(tx *sqlate.Tx) (row, error) {
			r, err := s.lock.One(ctx, tx, query.Args{"id": id})
			if err != nil {
				return row{}, missing(id, err)
			}
			if r.Active {
				return r, nil
			}
			if err := served(r); err != nil {
				return row{}, err
			}
			if _, err := s.deactivate.Exec(ctx, tx, query.Args{"profile": r.Profile, "stage": r.Stage}); err != nil {
				return row{}, err
			}
			r, _, err = s.setActive.One(ctx, tx, query.Args{"id": id, "active": true})
			return r, err
		}, nil)
		if !errors.Is(err, sqlate.ErrUniqueViolation) || ctx.Err() != nil {
			return r, err
		}
	}
}

func (s *store) deactivateOne(ctx context.Context, id string) (row, error) {
	return s.db.Transact(ctx, func(tx *sqlate.Tx) (row, error) {
		r, err := s.lock.One(ctx, tx, query.Args{"id": id})
		if err != nil {
			return row{}, missing(id, err)
		}
		if !r.Active {
			return r, nil
		}
		r, _, err = s.setActive.One(ctx, tx, query.Args{"id": id, "active": false})
		return r, err
	}, nil)
}

func (s *store) page(ctx context.Context, filters []query.Filter, q web.Query) ([]row, web.Paging, error) {
	d := query.Directives{
		Sort:    []query.Sort{{Field: "created_at", Descending: true}, {Field: "id", Descending: true}},
		Filters: filters,
	}
	var (
		c   query.Collection[row]
		err error
	)
	if q.Cursor != "" {
		c, err = s.list.Continue(ctx, s.db, d, query.Cursor(q.Cursor), q.Size)
	} else {
		c, err = s.list.List(ctx, s.db, d, query.Page{Number: q.Page, Size: q.Size})
	}
	if err != nil {
		if errors.Is(err, query.ErrDirectives) {
			return nil, web.Paging{}, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
		}
		return nil, web.Paging{}, err
	}
	p := web.Paging{More: c.More, Next: string(c.Next)}
	if c.Total != query.NoTotal {
		p.Total = new(c.Total)
	}
	return c.Items, p, nil
}

func missing(id string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return err
}

func taken(o override, err error) error {
	if ce, ok := errors.AsType[*sqlate.ConstraintError](err); ok && errors.Is(err, sqlate.ErrUniqueViolation) && ce.Constraint == nameIndex {
		return fmt.Errorf("%w: %q of %s %s", ErrNameTaken, o.Name, o.Profile, o.Stage)
	}
	return err
}
