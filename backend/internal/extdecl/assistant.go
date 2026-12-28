package extdecl

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/antonbier/DreamHub/backend/internal/capability"
	"github.com/antonbier/DreamHub/backend/internal/perm"
	"github.com/antonbier/DreamHub/backend/internal/plan"
	"github.com/antonbier/DreamHub/backend/internal/store"
)

// Capabilities for assistants (X8, docs/assistant/DECLARATIVE_EXTENSIONS_PLAN.md).
// They are ordinary catalog entries, so the MCP layer shows them as tools
// (extension_list, extension_describe, extension_validate, extension_dry_run,
// extension_propose) under the token's allow-list and its owner's rights.
// Nothing here changes anything: extension.propose only makes a proposal a
// person confirms in the AI Center Inbox, and a manifest never carries a secret
// value (secrets are entered by a person, in DreamHub, after the plan).
//
// Every text that comes from a manifest is flagged Untrusted in the output
// schemas: an assistant may have written it, or a device may have answered it.

// Assistant is what the five capabilities need.
type Assistant struct {
	Service *Service
	Planner *Planner
	Poller  *Poller
	Catalog *capability.Registry
}

// Capability ids.
const (
	CapList     = "extension.list"
	CapDescribe = "extension.describe"
	CapValidate = "extension.validate"
	CapDryRun   = "extension.dry_run"
	CapPropose  = "extension.propose"
)

// DryRunInterval is the least time between two assistant probes by one token.
// A probe makes requests to the devices a manifest names.
const DryRunInterval = 15 * time.Second

func ustr(desc string) *capability.Schema {
	return &capability.Schema{Type: capability.String, Description: desc, Untrusted: true}
}

func ustrs(desc string) *capability.Schema {
	return &capability.Schema{Type: capability.Array, Description: desc, Items: ustr(desc)}
}

func enumField(desc string, values ...string) *capability.Schema {
	return &capability.Schema{Type: capability.String, Description: desc, Enum: values}
}

func boolField(desc string) *capability.Schema {
	return &capability.Schema{Type: capability.Boolean, Description: desc}
}

func intField(desc string) *capability.Schema {
	return &capability.Schema{Type: capability.Integer, Description: desc}
}

func objectOf(props map[string]*capability.Schema) *capability.Schema {
	return &capability.Schema{Type: capability.Object, Properties: props}
}

func arrayOf(item *capability.Schema) *capability.Schema {
	return &capability.Schema{Type: capability.Array, Items: item}
}

var manifestInput = &capability.Schema{Type: capability.String, MaxLength: MaxManifestBytes,
	Description: "The extension manifest as one JSON document, written as text (see the resource dreamhub://docs/extension-spec). It holds no secret values: secrets are declared by name and entered by a person."}

// summarySchema describes Describe's map.
func summarySchema() *capability.Schema {
	step := objectOf(map[string]*capability.Schema{
		"kind": enumField("step kind", "http", "wol", "wait", "notify"), "method": enumField("HTTP method", "GET", "POST", "PUT"),
		"host": ustr("host the request goes to"), "path": ustr("path and query"),
		"mac": ustr("MAC address"), "broadcast": ustr("broadcast address"), "seconds": intField("seconds to wait"), "text": ustr("notice text"),
	})
	return objectOf(map[string]*capability.Schema{
		"id": ustr("extension id"), "name": ustr("name"), "description": ustr("description"),
		"hosts": ustrs("hosts the extension may contact"), "internet": boolField("may contact hosts outside the home network"),
		"selfSigned": boolField("accepts self-signed certificates"), "secrets": ustrs("names of the secrets a person must enter"),
		"widgets": intField("number of widgets"),
		"sources": arrayOf(objectOf(map[string]*capability.Schema{
			"id": ustr("source id"), "every": intField("seconds between reads"), "kind": enumField("kind", "http", "capability"),
			"method": enumField("HTTP method", "GET", "POST", "PUT"), "host": ustr("host"), "path": ustr("path and query"), "capability": ustr("catalog capability read"),
		})),
		"actions": arrayOf(objectOf(map[string]*capability.Schema{
			"id": ustr("action id"), "title": ustr("button label"), "permission": enumField("permission needed", "control", "system"),
			"safeToAutomate": boolField("the author says a rule may run it"), "steps": arrayOf(step),
		})),
		"events":  arrayOf(objectOf(map[string]*capability.Schema{"id": ustr("event id"), "source": ustr("source"), "field": ustr("field")})),
		"webhook": objectOf(map[string]*capability.Schema{"event": ustr("event id"), "params": ustrs("parameter names")}),
	})
}

func reachSchema() *capability.Schema {
	return objectOf(map[string]*capability.Schema{
		"hosts": ustrs("new hosts"), "secrets": ustrs("new secrets"), "actions": ustrs("new actions"),
		"changedActions": ustrs("actions whose steps or permission changed"),
		"internet":       boolField("internet access switched on"), "selfSigned": boolField("self-signed access switched on"), "webhook": boolField("a webhook switched on"),
	})
}

// Register adds the five capabilities.
func (a *Assistant) Register() error {
	for _, e := range []capability.Entry{a.listEntry(), a.describeEntry(), a.validateEntry(), a.dryRunEntry(), a.proposeEntry()} {
		if err := a.Catalog.Register(e); err != nil {
			return err
		}
	}
	return nil
}

func (a *Assistant) listEntry() capability.Entry {
	return capability.Entry{
		ID: CapList, Kind: capability.Read, Hub: "extensions", Perm: perm.ExtensionsManage,
		Title:       "List declarative extensions",
		Description: "Lists the declarative extensions installed on the box (id, name, whether it is paused, revision). Use extension.describe for one extension's hosts, actions and widgets. Read only.",
		Output: objectOf(map[string]*capability.Schema{"rows": arrayOf(objectOf(map[string]*capability.Schema{
			"id": ustr("extension id"), "name": ustr("name"), "enabled": boolField("not paused"),
			"pausedReason": ustr("why it is paused, if it is"), "revision": intField("revision counter"),
		}))}),
		Read: func(ctx context.Context, c capability.Caller, _ capability.In) (capability.Out, error) {
			all, err := a.Service.List(ctx, c.Perms)
			if err != nil {
				return capability.Out{}, readError(err)
			}
			rows := make([]any, 0, len(all))
			for _, st := range all {
				rows = append(rows, map[string]any{"id": st.Manifest.ID, "name": st.Manifest.Name, "enabled": st.Enabled, "pausedReason": st.PausedReason, "revision": st.Revision})
			}
			return capability.Out{Rows: rows}, nil
		},
	}
}

func (a *Assistant) describeEntry() capability.Entry {
	return capability.Entry{
		ID: CapDescribe, Kind: capability.Read, Hub: "extensions", Perm: perm.ExtensionsManage,
		Title:       "Describe a declarative extension",
		Description: "Describes one installed extension as plain lists: the hosts it contacts, the secrets it needs, what it reads, what its buttons send and which widgets it shows. Never returns header values, request bodies or secret values. Read only.",
		Input: &capability.Schema{Type: capability.Object, Required: []string{"id"}, Properties: map[string]*capability.Schema{
			"id": {Type: capability.String, MaxLength: 64, Description: "the extension id, as extension.list gives it"},
		}},
		Output: objectOf(map[string]*capability.Schema{"data": mergeProps(summarySchema(), map[string]*capability.Schema{
			"enabled": boolField("not paused"), "revision": intField("revision counter"),
		})}),
		Read: func(ctx context.Context, c capability.Caller, in capability.In) (capability.Out, error) {
			id, _ := in.Args["id"].(string)
			st, err := a.Service.Get(ctx, c.Perms, id)
			if err != nil {
				return capability.Out{}, readError(err)
			}
			d := Describe(st.Manifest)
			d["enabled"], d["revision"] = st.Enabled, st.Revision
			return capability.Out{Data: d}, nil
		},
	}
}

func mergeProps(s *capability.Schema, extra map[string]*capability.Schema) *capability.Schema {
	for k, v := range extra {
		s.Properties[k] = v
	}
	return s
}

func (a *Assistant) validateEntry() capability.Entry {
	return capability.Entry{
		ID: CapValidate, Kind: capability.Read, Hub: "extensions", Perm: perm.ExtensionsManage,
		Title:       "Check an extension manifest",
		Description: "Checks a manifest against the extension format without saving anything and without contacting any device: lists every problem (path and message), and for a valid one the plain summary a person will be shown and, when the id is already installed, what the change would widen (new hosts, secrets, actions). Read only.",
		Input:       &capability.Schema{Type: capability.Object, Required: []string{"manifest"}, Properties: map[string]*capability.Schema{"manifest": manifestInput}},
		Output: objectOf(map[string]*capability.Schema{"data": objectOf(map[string]*capability.Schema{
			"valid":   boolField("the manifest is valid"),
			"issues":  arrayOf(objectOf(map[string]*capability.Schema{"path": ustr("where in the document"), "message": ustr("what is wrong")})),
			"summary": summarySchema(), "installed": boolField("an extension with this id exists"), "widens": reachSchema(),
			"unallowed": ustrs("capabilities the manifest reads that this token may not use"),
		})}),
		Read: func(ctx context.Context, c capability.Caller, in capability.In) (capability.Out, error) {
			raw, _ := in.Args["manifest"].(string)
			if err := need(c.Perms); err != nil {
				return capability.Out{}, readError(err)
			}
			m, _, err := a.Service.Canonical([]byte(raw))
			var ve *ValidationError
			if errors.As(err, &ve) {
				issues := make([]any, 0, len(ve.Issues))
				for _, is := range ve.Issues {
					issues = append(issues, map[string]any{"path": is.Path, "message": is.Message})
				}
				return capability.Out{Data: map[string]any{"valid": false, "issues": issues}}, nil
			}
			if err != nil {
				return capability.Out{}, readError(err)
			}
			out := map[string]any{"valid": true, "summary": Describe(m)}
			old, err := a.Service.Existing(ctx, c.Perms, m.ID)
			if err != nil {
				return capability.Out{}, readError(err)
			}
			out["installed"] = old != nil
			if old != nil {
				out["widens"] = Widening(old.Manifest, m)
			}
			if bad := notAllowed(m, c.Allowed); len(bad) > 0 {
				out["unallowed"] = bad
			}
			return capability.Out{Data: out}, nil
		},
	}
}

func (a *Assistant) dryRunEntry() capability.Entry {
	return capability.Entry{
		ID: CapDryRun, Kind: capability.Read, Hub: "extensions", Perm: perm.ExtensionsManage,
		// Sensitive: a probe sends requests from the box to the hosts the
		// manifest names and returns what it picks, so a token gets it only
		// when its allow-list names it. Not in the default list.
		Sensitive:   true,
		Limits:      capability.Limits{MinInterval: DryRunInterval, Timeout: 60 * time.Second},
		Title:       "Try an extension's sources once",
		Description: "Reads every source of a manifest once with a plain GET request (sources can only GET), only from the hosts it lists (home network only unless the manifest asks for internet access), and returns the values its `pick` rules select, as the widgets would see them. Actions are never run, nothing is saved, and no stored secret is used: a source that needs a secret reports that it is missing. A device that changes state when it is merely asked (a GET to a switch URL) will do so: only probe addresses the person named. Capability sources work only for capabilities this token may use. At most once every " + DryRunInterval.String() + ".",
		Input:       &capability.Schema{Type: capability.Object, Required: []string{"manifest"}, Properties: map[string]*capability.Schema{"manifest": manifestInput}},
		Output: objectOf(map[string]*capability.Schema{"data": objectOf(map[string]*capability.Schema{
			"sources": arrayOf(objectOf(map[string]*capability.Schema{
				"source": ustr("source id"), "reachable": boolField("the read worked"), "code": ustr("failure code"), "message": ustr("failure reason"),
				"fields": arrayOf(objectOf(map[string]*capability.Schema{"name": ustr("field name"), "value": ustr("value read from the device")})),
			})),
			"note": ustr("what a probe does and does not do"),
		})}),
		Read: func(ctx context.Context, c capability.Caller, in capability.In) (capability.Out, error) {
			raw, _ := in.Args["manifest"].(string)
			if err := need(c.Perms); err != nil {
				return capability.Out{}, readError(err)
			}
			if a.Poller == nil {
				return capability.Out{}, &capability.Error{Code: capability.CodeUnavailable, Message: "extensions are not available"}
			}
			m, _, err := a.Service.Canonical([]byte(raw))
			if err != nil {
				return capability.Out{}, readError(err)
			}
			// A capability source reads as the owner, so the token's own
			// allow-list must cover it too; otherwise a probe would be a way
			// around the list.
			if bad := notAllowed(m, c.Allowed); len(bad) > 0 {
				return capability.Out{}, &capability.Error{Code: capability.CodeForbidden, Message: "this token may not use " + strings.Join(bad, ", ") + ", so a source cannot read it"}
			}
			// nil secrets: an assistant's probe never sends a stored secret.
			views := a.Poller.Probe(ctx, c.User, m, nil)
			srcs := make([]any, 0, len(views))
			for _, v := range views {
				names := make([]string, 0, len(v.Fields))
				for k := range v.Fields {
					names = append(names, k)
				}
				sort.Strings(names)
				fields := make([]any, 0, len(names))
				for _, k := range names {
					fields = append(fields, map[string]any{"name": k, "value": fmt.Sprint(v.Fields[k])})
				}
				srcs = append(srcs, map[string]any{"source": v.Source, "reachable": v.Reachable, "code": v.Code, "message": v.Message, "fields": fields})
			}
			return capability.Out{Data: map[string]any{"sources": srcs, "note": "Read only: no action ran, nothing was saved and no stored secret was used."}}, nil
		},
	}
}

func (a *Assistant) proposeEntry() capability.Entry {
	return capability.Entry{
		ID: CapPropose, Kind: capability.Plan, Hub: "extensions", Perm: perm.ExtensionsManage,
		Title:       "Propose a declarative extension",
		Description: "Prepares adding a declarative extension (or, when its id is already installed, changing it) and returns a preview of the hosts it will contact, the secrets it needs, what it reads, what its buttons can send and the widgets it shows. Run extension.validate first and extension.dry_run if allowed. The manifest carries no secret values and cannot run code.",
		Input:       &capability.Schema{Type: capability.Object, Required: []string{"manifest"}, Properties: map[string]*capability.Schema{"manifest": manifestInput}},
		Plan: func(ctx context.Context, c capability.Caller, args map[string]any) (plan.Plan, error) {
			raw, _ := args["manifest"].(string)
			if err := need(c.Perms); err != nil {
				return plan.Plan{}, readError(err)
			}
			m, _, err := a.Service.Canonical([]byte(raw))
			if err != nil {
				return plan.Plan{}, readError(err)
			}
			// What an extension reads, it reads as its owner; a token may
			// only propose reads it could make itself.
			if bad := notAllowed(m, c.Allowed); len(bad) > 0 {
				return plan.Plan{}, &capability.Error{Code: capability.CodeForbidden, Message: "this token may not use " + strings.Join(bad, ", ") + ", so a source cannot read it"}
			}
			p, err := a.Planner.Upsert(ctx, c.User, []byte(raw))
			if err != nil {
				return plan.Plan{}, readError(err)
			}
			return p, nil
		},
	}
}

// notAllowed lists the capabilities a manifest's sources read that allowed
// (a token's allow-list; nil: no list) does not cover.
func notAllowed(m Manifest, allowed func(string) bool) []string {
	if allowed == nil {
		return nil
	}
	var bad []string
	for _, s := range m.Sources {
		if s.Capability != nil && !allowed(s.Capability.ID) {
			bad = append(bad, s.Capability.ID)
		}
	}
	return bad
}

// readError turns a service error into the capability error a model sees.
func readError(err error) error {
	var ve *ValidationError
	var ce *capability.Error
	switch {
	case errors.As(err, &ce):
		return ce
	case errors.As(err, &ve):
		parts := make([]string, 0, len(ve.Issues))
		for _, is := range ve.Issues {
			parts = append(parts, is.Path+": "+is.Message)
		}
		return &capability.Error{Code: capability.CodeInvalid, Message: "invalid_extension: " + strings.Join(parts, "; ")}
	case errors.Is(err, ErrForbidden):
		return &capability.Error{Code: capability.CodeForbidden, Message: "this profile may not manage extensions"}
	case errors.Is(err, store.ErrNotFound):
		return &capability.Error{Code: capability.CodeInvalid, Message: "no such extension"}
	}
	return err
}
