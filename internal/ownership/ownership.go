// Package ownership records which Nomad resources belong to which Caravan
// application.
//
// Records are stored in Nomad Variables (path "caravan/apps/<application>")
// rather than in the jobs themselves: Caravan never modifies a job to track it,
// so the job running in Nomad is exactly the one written in Git.
package ownership

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/nomadx"
)

const pathPrefix = "caravan/apps/"

// Resource is a resource owned by an application.
type Resource struct {
	Namespace string `json:"namespace"`
	ID        string `json:"id"`
	// Prune is false when the resource must never be deleted by Caravan.
	Prune bool `json:"prune"`
}

// Key identifies a resource.
func (r Resource) Key() string { return r.Namespace + "/" + r.ID }

// Revision is the Git commit last synced by an application.
type Revision struct {
	SHA     string    `json:"sha"`
	Author  string    `json:"author,omitempty"`
	Message string    `json:"message,omitempty"`
	Time    time.Time `json:"time"`
}

// Record lists the resources owned by an application and the last commit it
// synced.
type Record struct {
	Application string     `json:"application"`
	Resources   []Resource `json:"resources"`
	Revision    *Revision  `json:"revision,omitempty"`
	// Pin is set when the application was rolled back to an older commit:
	// Caravan keeps that commit deployed until a sync of the latest one.
	Pin       *Revision `json:"pin,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`

	modifyIndex uint64
}

// Owns reports whether the record contains a resource.
func (r *Record) Owns(namespace, id string) (Resource, bool) {
	for _, res := range r.Resources {
		if res.Namespace == namespace && res.ID == id {
			return res, true
		}
	}
	return Resource{}, false
}

// Set adds or updates a resource.
func (r *Record) Set(res Resource) {
	for i, existing := range r.Resources {
		if existing.Key() == res.Key() {
			r.Resources[i] = res
			return
		}
	}
	r.Resources = append(r.Resources, res)
	sort.Slice(r.Resources, func(i, j int) bool { return r.Resources[i].Key() < r.Resources[j].Key() })
}

// Remove deletes a resource from the record.
func (r *Record) Remove(namespace, id string) {
	out := r.Resources[:0]
	for _, res := range r.Resources {
		if res.Namespace != namespace || res.ID != id {
			out = append(out, res)
		}
	}
	r.Resources = out
}

// Store reads and writes ownership records.
type Store struct {
	cluster   nomadx.Cluster
	namespace string
}

// NewStore returns a store keeping records in the given Nomad namespace.
func NewStore(cluster nomadx.Cluster, namespace string) *Store {
	return &Store{cluster: cluster, namespace: namespace}
}

// Load returns the record of an application (empty if none exists yet).
func (s *Store) Load(ctx context.Context, app string) (*Record, error) {
	v, err := s.cluster.ReadVariable(ctx, s.namespace, pathPrefix+app)
	if errors.Is(err, nomadx.ErrNotFound) {
		return &Record{Application: app}, nil
	}
	if err != nil {
		if strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "Permission denied") {
			return nil, fmt.Errorf("reading ownership of %s: %w: the Nomad token cannot read the variables under caravan/ (see deploy/nomad/caravan.policy.hcl)", app, err)
		}
		return nil, fmt.Errorf("reading ownership of %s: %w", app, err)
	}
	rec := &Record{Application: app}
	if raw := v.Items["record"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), rec); err != nil {
			return nil, fmt.Errorf("decoding ownership of %s: %w", app, err)
		}
	}
	rec.modifyIndex = v.ModifyIndex
	return rec, nil
}

// Save writes a record with a check-and-set on the version that was loaded.
func (s *Store) Save(ctx context.Context, rec *Record) error {
	if len(rec.Resources) == 0 && rec.modifyIndex == 0 {
		return nil
	}
	rec.UpdatedAt = time.Now().UTC()
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	v := &api.Variable{
		Namespace:   s.namespace,
		Path:        pathPrefix + rec.Application,
		Items:       api.VariableItems{"record": string(raw)},
		ModifyIndex: rec.modifyIndex,
	}
	if err := s.cluster.WriteVariable(ctx, v); err != nil {
		return fmt.Errorf("saving ownership of %s: %w", rec.Application, err)
	}
	// Reload to learn the new modify index.
	fresh, err := s.Load(ctx, rec.Application)
	if err != nil {
		return err
	}
	rec.modifyIndex = fresh.modifyIndex
	return nil
}

// Delete removes the record of an application, so its jobs are no longer
// owned by any application.
func (s *Store) Delete(ctx context.Context, app string) error {
	rec, err := s.Load(ctx, app)
	if err != nil || rec.modifyIndex == 0 {
		return err
	}
	if err := s.cluster.DeleteVariable(ctx, s.namespace, pathPrefix+app, rec.modifyIndex); err != nil && !errors.Is(err, nomadx.ErrNotFound) {
		return fmt.Errorf("deleting ownership of %s: %w", app, err)
	}
	return nil
}

// Owners returns, for every resource owned by any application, the name of
// its owner. It is used to detect two applications claiming the same job.
func (s *Store) Owners(ctx context.Context) (map[string]string, error) {
	metas, err := s.cluster.ListVariables(ctx, s.namespace, pathPrefix)
	if err != nil {
		return nil, fmt.Errorf("listing ownership records: %w", err)
	}
	owners := map[string]string{}
	for _, m := range metas {
		app := strings.TrimPrefix(m.Path, pathPrefix)
		rec, err := s.Load(ctx, app)
		if err != nil {
			return nil, err
		}
		for _, r := range rec.Resources {
			owners[r.Key()] = app
		}
	}
	return owners, nil
}
