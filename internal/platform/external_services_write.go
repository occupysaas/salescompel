package platform

import (
	"context"
	"net/http"

	"salescompel/internal/credentials"
	"salescompel/internal/extsvc"
	"salescompel/internal/metadeploy"
)

// Writes of the External Services Setup endpoints (D105-16). The records
// login can't write the catalog revision, so a write is a Metadata API
// deploy that the metadata worker applies as the owner, as validation rules
// do (deployRuleChange): the worker checks the Named Credential, the counts
// and the update rules against the row it locks, stores the registration
// and bumps sc_catalog.revisions and sc_setup.revisions. Setup reads the
// stored row read-only first, then builds, converts and models the file
// with no transaction open, and refuses early what the deploy would refuse
// for the file alone.

func servicePending(name string) error {
	return invalid("DUPLICATE_VALUE", name+" waits for conversion of registrations stored before this version; try again after the metadata worker has run.")
}

// loadForWrite reads the registration key in a read-only transaction and
// refuses one stored before Plan 105 that the conversion hasn't taken yet.
// name is the name the write takes ("" for the stored one).
func loadForWrite(ctx context.Context, s *Store, p Principal, key, name string) (*extsvc.Stored, error) {
	var stored *extsvc.Stored
	err := s.withinTx(ctx, p, serviceReadTx, func(sc *Store, p Principal) error {
		var err error
		if stored, err = extsvc.Load(ctx, sc.tx, p.Tenant, key); err != nil {
			return err
		}
		if name == "" && stored != nil {
			name = stored.Name
		}
		if name == "" {
			return nil
		}
		pending, err := credentials.Pending(ctx, sc.tx, p.Tenant, extsvc.MetadataType, name)
		if err != nil {
			return err
		}
		if pending {
			return servicePending(name)
		}
		return nil
	})
	return stored, err
}

// writeExternalService creates (pathName "") or updates a registration.
func writeExternalService(ctx context.Context, s *Store, p Principal, r *http.Request, pathName string) (any, error) {
	var b serviceBody
	if err := readServiceBody(r, &b); err != nil {
		return nil, err
	}
	name, err := serviceName(pathName, b.Name)
	if err != nil {
		return nil, err
	}
	key := name
	if pathName != "" {
		key = pathName
	}
	var stored *extsvc.Stored
	if pathName != "" || name != "" {
		if stored, err = loadForWrite(ctx, s, p, key, name); err != nil {
			return nil, err
		}
	}
	switch {
	case pathName != "" && stored == nil:
		return nil, serviceNotFound()
	case pathName == "" && stored != nil:
		return nil, invalid("DUPLICATE_VALUE", "An External Service named "+stored.Name+" already exists.")
	case pathName != "" && name == "":
		name = stored.Name
	}
	// No transaction is open from here until the deploy is queued.
	f, err := serviceMetadata(name, &b, stored)
	if err != nil {
		return nil, serviceRefusal(err)
	}
	_, model, issues := convertSetupService(f.md)
	if len(issues) > 0 {
		return nil, issuesRefusal(issues)
	}
	f.inheritOperations(model)
	zip, err := metadeploy.ExternalServiceChangeZip(f.node, f.md.Name, false)
	if err != nil {
		return nil, err
	}
	if err := deployRuleChange(ctx, s, p, zip); err != nil {
		return nil, err
	}
	return serviceDetail(ctx, s, p, f.md.Name)
}

// deleteExternalService deletes a registration with a destructive deploy,
// whose step refuses it while a flow uses the registration.
func deleteExternalService(ctx context.Context, s *Store, p Principal, name string) error {
	stored, err := loadForWrite(ctx, s, p, name, "")
	if err != nil {
		return err
	}
	if stored == nil {
		return serviceNotFound()
	}
	zip, err := metadeploy.ExternalServiceChangeZip(nil, stored.Name, true)
	if err != nil {
		return err
	}
	return deployRuleChange(ctx, s, p, zip)
}
