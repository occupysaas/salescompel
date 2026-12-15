package metadeploy

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
)

func isFlowType(kind string) bool { return kind == "Flow" || kind == "FlowDefinition" }

// flowMember resolves a retrieve member that ListMetadata does not list: a
// Flow X-n (version n of X), and a FlowDefinition X of a flow that has no
// deployed definition file. Names match without regard to case.
func flowMember(ctx context.Context, tx pgx.Tx, kind, name string) (mdapi.FileProperties, bool, error) {
	p := mdapi.FileProperties{Type: kind}
	base, n := name, 0
	if kind == "Flow" {
		var err error
		if base, n, err = flowName(name); err != nil {
			return p, false, nil
		}
	}
	d, versions, found, err := flow.Get(ctx, tx, base)
	if err != nil || !found {
		return p, false, err
	}
	at := d.CreatedAt
	if kind == "FlowDefinition" {
		p.FullName, p.FileName = d.APIName, "flowDefinitions/"+d.APIName+".flowDefinition"
	} else {
		if n == 0 {
			n = d.Latest
		}
		v, ok := version(versions, n)
		if !ok {
			return p, false, nil
		}
		p.FullName = d.APIName
		if name != base {
			p.FullName = fmt.Sprintf("%s-%d", d.APIName, n)
		}
		p.FileName, p.LastModifiedByID, at = "flows/"+p.FullName+".flow", v.DeployedBy, v.DeployedAt
	}
	p.LastModifiedDate = at.UTC().Format(time.RFC3339Nano)
	p.CreatedDate, p.CreatedByID = p.LastModifiedDate, p.LastModifiedByID
	return p, true, nil
}

func version(versions []flow.Version, n int) (flow.Version, bool) {
	for _, v := range versions {
		if v.Number == n {
			return v, true
		}
	}
	return flow.Version{}, false
}

// flowContent returns the stored bytes of a Flow version (X: the latest; X-n:
// version n) or of a FlowDefinition. A flow without a deployed definition file
// gets a generated one that names the real active version, 0 when none.
func flowContent(ctx context.Context, tx pgx.Tx, p mdapi.FileProperties) ([]byte, error) {
	base, n := p.FullName, 0
	if p.Type == "Flow" {
		var err error
		if base, n, err = flowName(p.FullName); err != nil {
			return nil, err
		}
	}
	d, versions, found, err := flow.Get(ctx, tx, base)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("missing stored component %s", p.FullName)
	}
	if p.Type == "FlowDefinition" {
		if d.DefinitionFile != nil {
			return d.DefinitionFile, nil
		}
		active := 0
		if d.ActiveVersion != nil {
			active = *d.ActiveVersion
		}
		return node("FlowDefinition", "activeVersionNumber", strconv.Itoa(active)).Marshal(), nil
	}
	if n == 0 {
		n = d.Latest
	}
	v, ok := version(versions, n)
	if !ok {
		return nil, fmt.Errorf("missing stored component %s", p.FullName)
	}
	return v.Content, nil
}
