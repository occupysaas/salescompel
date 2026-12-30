package metadeploy

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// A flow names its outbound messages in its content only, so a delete and the
// check at the end of a deploy read the flows that can still run (D98-15).

// addMessages puts the messages of a checked Workflow file, and the stored ones
// it leaves, into the deploy's catalog, so that a flow of the same bundle
// (ranked after it) compiles against them. The map is copied, never changed in
// place.
func (s *Snapshot) addMessages(obj metadata.Object, set workflow.Set) {
	names := map[string]string{}
	for name, m := range set.Messages {
		if runs, _ := CheckOutbound(&s.Snapshot, obj, m); runs {
			names[strings.ToLower(name)] = name
		}
	}
	s.setMessages(obj.Name, names)
}

// addUncheckedMessages adds to snap the stored messages that nothing has checked
// yet and that can be sent. It writes nothing. An import checks them before it
// deploys (CheckTenantMessages), so its dry run counts on them as well.
func addUncheckedMessages(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot) error {
	rows, err := messageRows(ctx, tx, snap.Tenant, "", true)
	if err != nil {
		return err
	}
	checks, err := checkRows(ctx, tx, snap, rows)
	if err != nil {
		return err
	}
	for _, c := range checks {
		if c.runs {
			snap.AddOutboundMessage(c.Object, c.Name)
		}
	}
	return nil
}

// dropMessages takes deleted messages out of the deploy's catalog.
func (s *Snapshot) dropMessages(object string, names []string) {
	left := maps.Clone(s.OutboundMessages[strings.ToLower(object)])
	for _, name := range names {
		delete(left, strings.ToLower(name))
	}
	s.setMessages(object, left)
}

func (s *Snapshot) setMessages(object string, names map[string]string) {
	all := maps.Clone(s.OutboundMessages)
	if all == nil {
		all = map[string]map[string]string{}
	}
	all[strings.ToLower(object)] = names
	s.OutboundMessages = all
}

// messageFlow is a flow version that can still run: the active one, or one with
// scheduled work that hasn't run (Waiting).
type messageFlow struct {
	Name    string
	Version int
	Content []byte
	Waiting bool
	Active  bool
}

func storedMessageFlows(ctx context.Context, tx pgx.Tx, tenant string) ([]messageFlow, error) {
	rows, err := tx.Query(ctx, `select api_name,version_number,content,waiting,version_number is not distinct from active_version from (
	 select d.api_name,d.active_version,v.version_number,v.content,exists(select from sc_flow.scheduled_items i
	  where i.tenant_id=v.tenant_id and i.version_id=v.id and i.state in ('pending','running')) as waiting
	 from sc_catalog.flow_definitions d join sc_catalog.flow_versions v on (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
	 where d.tenant_id=$1) f where version_number=active_version or waiting order by api_name COLLATE "C",version_number`, tenant)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[messageFlow])
}

// MessageFlow is a stored flow version that can still run and sends a message.
type MessageFlow struct {
	Name            string
	Version         int
	Active, Waiting bool
}

// FlowsWithMessage lists, for Setup, the flow versions that keep the message
// name of object from being deleted (D98-15), by name and version.
func FlowsWithMessage(ctx context.Context, tx pgx.Tx, tenant, object, name string) ([]MessageFlow, error) {
	flows, err := storedMessageFlows(ctx, tx, tenant)
	if err != nil {
		return nil, err
	}
	var out []MessageFlow
	for _, f := range flows {
		if flowUsesMessage(f.Content, object, name) {
			out = append(out, MessageFlow{Name: f.Name, Version: f.Version, Active: f.Active, Waiting: f.Waiting})
		}
	}
	return out, nil
}

// messageFlows is storedMessageFlows at this point of the validation: a flow
// that this deploy touches is taken from what validate knows of it.
func (s *Snapshot) messageFlows(ctx context.Context) ([]messageFlow, error) {
	stored, err := storedMessageFlows(ctx, s.Tx, s.Tenant)
	if err != nil {
		return nil, err
	}
	var out []messageFlow
	for _, f := range stored {
		st := s.flows[strings.ToLower(f.Name)]
		if st == nil {
			out = append(out, f)
		} else if f.Waiting && f.Version != st.active && st.has(f.Version) {
			f.Content, f.Active = st.versions[f.Version], false
			out = append(out, f)
		}
	}
	for _, st := range s.flows {
		if st.active != 0 {
			out = append(out, messageFlow{Name: st.name, Version: st.active, Content: st.versions[st.active], Active: true})
		}
	}
	slices.SortFunc(out, func(a, b messageFlow) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), cmp.Compare(a.Version, b.Version))
	})
	return out, nil
}

// flowUsesMessage tells whether a flow version sends the message name of
// object. A version that can't be read uses it when it holds the name at all,
// and one that doesn't say its object when an action has that name: the delete
// is refused rather than guessed.
func flowUsesMessage(content []byte, object, name string) bool {
	n, err := mdapi.ParseTree("flow", content)
	if err != nil {
		return bytes.Contains(bytes.ToLower(content), []byte(strings.ToLower(name)))
	}
	for _, c := range n.Children {
		if c.Name != "start" {
			continue
		}
		if of := strings.TrimSpace(c.Value("object")); of != "" && !strings.EqualFold(of, object) {
			return false
		}
	}
	return slices.ContainsFunc(n.Children, func(c *mdapi.Node) bool {
		if c.Name != "actionCalls" || !strings.EqualFold(strings.TrimSpace(c.Value("actionType")), "outboundMessage") {
			return false
		}
		sent, ok := flow.MessageName(object, strings.TrimSpace(c.Value("actionName")))
		return ok && strings.EqualFold(sent, name)
	})
}

// messageUser names the first of flows that sends the message, or "".
func messageUser(flows []messageFlow, object, name string) string {
	for _, f := range flows {
		if flowUsesMessage(f.Content, object, name) {
			return f.Name
		}
	}
	return ""
}

// deletedMessages lists, sorted, the messages of set that a delete of kind and
// name takes: one, or every one with the whole file (kind "").
func deletedMessages(set workflow.Set, kind, name string) []string {
	if kind != "" && kind != "OutboundMessage" {
		return nil
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(set.Messages)), func(n string) bool {
		return kind != "" && !strings.EqualFold(n, name)
	})
}

// messageInUse is the text that refuses a delete of the named messages, or ""
// when none of flows sends one.
func messageInUse(flows []messageFlow, object string, names []string) string {
	for _, name := range names {
		if user := messageUser(flows, object, name); user != "" {
			return fmt.Sprintf("WorkflowOutboundMessage %s.%s is used by flow %s.", object, name, user)
		}
	}
	return ""
}
