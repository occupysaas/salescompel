# Translations

## ADDED Requirements

### Requirement: Complete catalogs

The de, fr, pt_BR and iw catalogs SHALL contain exactly the keys of the en_US catalog and SHALL be registered with coverage `complete`.

#### Scenario: Missing key

- **WHEN** a key exists in en_US and not in a complete catalog
- **THEN** repository validation and the web tests fail and name the catalog and the key.

#### Scenario: Unknown key

- **WHEN** a catalog has a key that en_US does not have
- **THEN** repository validation and the web tests fail and name the catalog and the key.

### Requirement: Placeholders

A translated message SHALL use the same named placeholders as its en_US message.

#### Scenario: Placeholder differs

- **WHEN** a translated message drops, adds or renames a placeholder
- **THEN** repository validation and the web tests fail and name the catalog and the key.

### Requirement: Consistent object terms

Within one catalog, an object SHALL be called by one term: Account and Opportunity in German, piste for a lead in French, and “modo de exibição de lista” for a list view in Brazilian Portuguese.

#### Scenario: German account

- **WHEN** the app is shown in German
- **THEN** the navigation, the Account ID field and lead conversion all say Account.
