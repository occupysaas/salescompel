# GraphQL API

## ADDED Requirements

### Requirement: The endpoint

The server SHALL answer `POST /services/data/v65.0/graphql` with one JSON body holding `query`, an optional `operationName` and optional `variables`. Invalid JSON or a missing query SHALL be HTTP 400; a GraphQL syntax, validation or field error SHALL be HTTP 200 with an `errors` list of message, locations and path.

#### Scenario: Parse error

- **WHEN** the query is not valid GraphQL
- **THEN** the response is 200 with one error naming the syntax problem and no data.

#### Scenario: Bad body

- **WHEN** the body is not JSON or has no query
- **THEN** the response is 400.

### Requirement: Records

`uiapi.query` SHALL have one connection field per object the caller can read, taking `first`, `after`, `where` and `orderBy`, and returning `edges { node cursor }`, `pageInfo` and `totalCount`. A node SHALL expose `Id` and every described field, with value wrappers for scalars, relationship objects for lookups and connections for child relationships. A filter SHALL support equality, inequality, ranges, sets, `like` and multi-select includes, combined with `AND` and `OR`. `first` SHALL default to 10 and be at most 2,000, and `after` SHALL be an opaque cursor.

#### Scenario: Filter and page

- **WHEN** a client asks for Accounts named "Acme" with `first: 5`
- **THEN** at most five matching Accounts are returned, each with the requested fields, and `pageInfo.hasNextPage` says whether more exist.

#### Scenario: Parent and child

- **WHEN** a Contact query selects its `Account` parent and an Account query selects its `Contacts` children with `first: 5`
- **THEN** the parent's selected fields and at most five child rows are returned with each node.

#### Scenario: Aggregate

- **WHEN** the selection asks for `totalCount` or `aggregate { count { value } }`
- **THEN** the count over the same filter is returned.

### Requirement: Object info and introspection

`uiapi.objectInfos` SHALL describe the named objects, or all readable objects, with their fields and child relationships. `__schema` and `__type` SHALL describe the request's schema.

#### Scenario: Hidden object

- **WHEN** the caller cannot read an object
- **THEN** it does not appear in the schema, in object info or in introspection.

### Requirement: Access

Every record query SHALL run as the caller through the SOQL engine, so object and field permissions, sharing and the API Enabled and scope checks apply as they do on REST. Mutations SHALL be refused.

#### Scenario: Hidden field

- **WHEN** a caller selects or filters a field their field-level security hides
- **THEN** the response carries a GraphQL error with code `INVALID_FIELD` and no value for it.
