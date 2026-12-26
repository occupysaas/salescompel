"""Independent live connector probe. All credentials arrive through the environment."""
import json
import os
import sys
from datetime import datetime
from importlib.metadata import version
from pathlib import Path


def main():
    if sys.argv[1:] == ['--version']:
        print(version('simple-salesforce'))
        return 0
    from simple_salesforce import Salesforce
    from requests import Session

    class BoundedSession(Session):
        def request(self, *args, **kwargs):
            kwargs.setdefault('timeout', 30)
            return super().request(*args, **kwargs)

    result = {'version': version('simple-salesforce'), 'assertions': [], 'observations': {}, 'identities': {}, 'cleanup': []}
    record_id = None
    sf = Salesforce(instance_url=os.environ['COMPAT_PROBE_URL'], session_id=os.environ['COMPAT_PROBE_TOKEN'], version=os.environ['COMPAT_API_VERSION'], session=BoundedSession())
    if sys.argv[1:] == ['--person-accounts']:
        try:
            record_id = sf.Account.create(json.loads(os.environ['COMPAT_PROBE_BODY']))['id']
            try:
                email = 'python78@example.org'
                sf.Account.update(record_id, {'PersonEmail': email})
                person, = sf.query("SELECT PersonContactId FROM Account WHERE Id = '%s'" % record_id)['records']
                contact, = sf.query("SELECT AccountId, Email, IsPersonAccount FROM Contact WHERE Id = '%s'"
                                    % person['PersonContactId'])['records']
                print(json.dumps({'mirrored': contact['IsPersonAccount'] and
                                  contact['AccountId'] == record_id and contact['Email'] == email}))
            finally:
                sf.Account.delete(record_id)
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] == ['--record-create']:
        # One public create call; the parent checks the stored record.
        try:
            rows = getattr(sf, os.environ['COMPAT_PROBE_OBJECT'])
            print(json.dumps(rows.create(json.loads(os.environ['COMPAT_PROBE_BODY']))))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] == ['--lifecycle']:
        # Deleted rows in a query, then the updated and deleted lists, through
        # simple-salesforce's public calls. Only ids and flags are printed.
        try:
            ids = json.loads(os.environ['COMPAT_PROBE_BODY'])
            start, end = datetime.fromisoformat(ids['start']), datetime.fromisoformat(ids['end'])
            soql = "SELECT Id, IsDeleted FROM Account WHERE Id = '%s'" % ids['gone']
            every = sf.query_all(soql, include_deleted=True)
            plain = sf.query_all(soql)
            deleted = sf.Account.deleted(start, end)
            updated = sf.Account.updated(start, end)
            print(json.dumps({
                'all': [{'Id': r['Id'], 'IsDeleted': r['IsDeleted']} for r in every['records']],
                'plain': len(plain['records']),
                'deleted': [d['id'] for d in deleted['deletedRecords']],
                'updated': updated['ids'],
            }))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] == ['--bulk']:
        # Bulk API 2.0 through simple-salesforce's bulk2: an insert, two
        # upserts and a paged query. Only counts, job ids and names are printed.
        try:
            import csv
            import io
            plan = json.loads(os.environ['COMPAT_PROBE_BODY'])
            accounts = sf.bulk2.Account

            def summary(parts):
                parts = parts if isinstance(parts, list) else [parts]
                return {
                    'job_id': parts[0].get('job_id'),
                    'processed': sum(int(p.get('numberRecordsProcessed') or 0) for p in parts),
                    'failed': sum(int(p.get('numberRecordsFailed') or 0) for p in parts),
                }

            inserted = summary(accounts.insert(csv_file=plan['insert']))
            first = summary(accounts.upsert(csv_file=plan['upsert1'], external_id_field=plan['key']))
            second = summary(accounts.upsert(csv_file=plan['upsert2'], external_id_field=plan['key']))
            chunks = accounts.query(plan['soql'], max_records=plan['page'])
            if isinstance(chunks, (str, bytes)):
                chunks = [chunks]
            names, pages = [], 0
            for chunk in chunks:
                text = chunk.decode('utf-8') if isinstance(chunk, bytes) else chunk
                pages += 1
                names.extend(row['Name'] for row in csv.DictReader(io.StringIO(text)))
            print(json.dumps({'insert': inserted, 'upsert1': first, 'upsert2': second, 'names': names, 'pages': pages}))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] in [['--search'], ['--quick-search'], ['--parameterized']]:
        try:
            command = sys.argv[1]
            if command == '--search':
                rows = sf.search(os.environ['COMPAT_PROBE_QUERY'])
            elif command == '--quick-search':
                # quick_search constructs FIND {term} using the unmodified client.
                rows = sf.quick_search(os.environ['COMPAT_PROBE_TERM'])
            else:
                rows = sf.restful('parameterizedSearch', params=json.loads(os.environ['COMPAT_PROBE_PARAMS']))
            print(json.dumps(rows))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] == ['--quotes-mirror']:
        try:
            ids = json.loads(os.environ['COMPAT_PROBE_BODY'])
            sf.OpportunityLineItem.update(ids['opportunityLine'], {
                'Quantity': 3, 'UnitPrice': 50, 'Discount': 20,
                'ServiceDate': '2027-01-15', 'SortOrder': 2,
            })
            line = sf.QuoteLineItem.get(ids['quoteLine'])
            quote = sf.Quote.get(ids['quote'])
            sf.Opportunity.update(ids['opportunity'], {'SyncedQuoteId': None})
            print(json.dumps({'line': line, 'quote': quote,
                              'isSyncing': sf.Quote.get(ids['quote'])['IsSyncing'],
                              'syncedQuote': sf.Opportunity.get(ids['opportunity'])['SyncedQuoteId']}))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] == ['--record-types']:
        # Records with and without RecordTypeId, and an id that isn't valid.
        try:
            ids = json.loads(os.environ['COMPAT_PROBE_BODY'])
            rows = getattr(sf, ids['object'])
            plain = rows.create({'Name': 'Compat P35 plain'})
            chosen = rows.create({'Name': 'Compat P35 chosen', 'RecordTypeId': ids['recordType']})
            refusal = None
            try:
                rows.create({'Name': 'Compat P35 invalid', 'RecordTypeId': ids['invalid']})
            except Exception as exc:
                refusal = {'type': type(exc).__name__, 'content': getattr(exc, 'content', None)}
            print(json.dumps({'plain': rows.get(plain['id']), 'chosen': rows.get(chosen['id']), 'refusal': refusal}))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    if sys.argv[1:] == ['--files-rest']:
        # Base64 create of an Attachment and a ContentVersion, query and
        # download of both bodies through simple-salesforce's public calls.
        # Only booleans are printed.
        try:
            import base64
            body = json.loads(os.environ['COMPAT_PROBE_BODY'])
            data = bytes(range(256)) * 8
            encoded = base64.b64encode(data).decode('ascii')
            attachment = sf.Attachment.create({'ParentId': body['parent'], 'Name': 'python-attachment.bin', 'ContentType': 'application/octet-stream', 'Body': encoded})
            created = sf.ContentVersion.create({'Title': 'Python version', 'PathOnClient': 'python-version.bin', 'VersionData': encoded})
            rows = sf.query("SELECT Id, Name, BodyLength FROM Attachment WHERE Id = '%s'" % attachment['id'])['records']
            versions = sf.query("SELECT Id, ContentDocumentId, ContentSize FROM ContentVersion WHERE Id = '%s'" % created['id'])['records']

            def download(path):
                response = sf.session.get(sf.base_url + path, headers=sf.headers, timeout=30)
                response.raise_for_status()
                return response.content

            print(json.dumps({
                'queried': len(rows) == 1 and rows[0]['BodyLength'] == len(data) and len(versions) == 1 and versions[0]['ContentSize'] == len(data) and bool(versions[0]['ContentDocumentId']),
                'attachmentSame': download('sobjects/Attachment/%s/Body' % attachment['id']) == data,
                'versionSame': download('sobjects/ContentVersion/%s/VersionData' % created['id']) == data,
            }))
            return 0
        except Exception as exc:
            # Exit 0 so the parent reads the error type and HTTP status.
            print(json.dumps({'error': type(exc).__name__, 'status': getattr(exc, 'status', None) or getattr(getattr(exc, 'response', None), 'status_code', None)}))
            return 0
    if sys.argv[1:] == ['--flow-views']:
        # Plan 66: FlowDefinitionView by API name, FlowVersionView filtered on
        # its definition, and describe of both views, through
        # simple-salesforce's public calls. Only ids, numbers, statuses, flags
        # and field names are printed.
        try:
            body = json.loads(os.environ['COMPAT_PROBE_BODY'])
            definitions = sf.query("SELECT Id, ApiName, ActiveVersionId, LatestVersionId, VersionNumber FROM FlowDefinitionView WHERE ApiName = '%s'" % body['apiName'])['records']
            versions = []
            if len(definitions) == 1:
                versions = sf.query("SELECT Id, FlowDefinitionViewId, VersionNumber, Status FROM FlowVersionView WHERE FlowDefinitionViewId = '%s'" % definitions[0]['Id'])['records']

            def picked(row, keys):
                return dict((k, row.get(k)) for k in keys)

            def described(name):
                d = getattr(sf, name).describe()
                out = picked(d, ['queryable', 'createable', 'updateable', 'deletable', 'retrieveable'])
                out['fields'] = [f['name'] for f in d['fields']]
                return out

            print(json.dumps({
                'definitions': [picked(r, ['Id', 'ApiName', 'ActiveVersionId', 'LatestVersionId', 'VersionNumber']) for r in definitions],
                'versions': [picked(r, ['Id', 'FlowDefinitionViewId', 'VersionNumber', 'Status']) for r in versions],
                'describe': {name: described(name) for name in ['FlowDefinitionView', 'FlowVersionView']},
            }))
            return 0
        except Exception as exc:
            # Exit 0 so the parent reads the error type, as --opportunities-query does.
            print(json.dumps({'error': type(exc).__name__}))
            return 0
    if sys.argv[1:] == ['--email-template']:
        # Plan 79: the template by DeveloperName, a logged emailSimple send
        # with it, and the logged email's subject read back, through
        # simple-salesforce's public calls. Only ids, flags and the subject
        # are printed.
        try:
            body = json.loads(os.environ['COMPAT_PROBE_BODY'])
            templates = sf.query("SELECT Id FROM EmailTemplate WHERE DeveloperName = '%s'" % body['developerName'])['records']
            if len(templates) != 1:
                print(json.dumps({'error': 'TemplateNotFound', 'found': len(templates)}))
                return 0
            sent = sf.restful('actions/standard/emailSimple', method='POST', data=json.dumps({'inputs': [{
                'emailTemplateId': templates[0]['Id'],
                'recipientId': body['recipientId'],
                'relatedRecordId': body['relatedRecordId'],
                'logEmailOnSend': True,
            }]}))
            emails = sf.query("SELECT Id, Subject FROM EmailMessage WHERE RelatedToId = '%s'" % body['relatedRecordId'])['records']
            print(json.dumps({
                'templateId': templates[0]['Id'],
                'success': [r.get('isSuccess') for r in sent],
                'emails': [e['Id'] for e in emails],
                'subject': emails[0]['Subject'] if len(emails) == 1 else None,
            }))
            return 0
        except Exception as exc:
            # Exit 0 so the parent reads the error type and HTTP status.
            print(json.dumps({'error': type(exc).__name__, 'status': getattr(exc, 'status', None)}))
            return 0
    if sys.argv[1:] == ['--person-fields']:
        # Plan 80: HasOptedOutOfEmail written and read back, and
        # EmailBouncedDate read, on a Contact the parent created, through
        # simple-salesforce's public calls. Only flags and the date are printed.
        try:
            body = json.loads(os.environ['COMPAT_PROBE_BODY'])
            status = sf.Contact.update(body['contactId'], {'HasOptedOutOfEmail': True})
            row = sf.Contact.get(body['contactId'])
            print(json.dumps({
                'updated': status == 204,
                'optedOut': row.get('HasOptedOutOfEmail'),
                'hasBouncedDate': 'EmailBouncedDate' in row,
                'bouncedDate': row.get('EmailBouncedDate'),
            }))
            return 0
        except Exception as exc:
            # Exit 0 so the parent reads the error type and HTTP status.
            print(json.dumps({'error': type(exc).__name__, 'status': getattr(exc, 'status', None)}))
            return 0
    if sys.argv[1:] == ['--assign-header-false']:
        # Plan 76: a Lead created with Sforce-Auto-Assign: FALSE through
        # simple-salesforce's public calls keeps the running user as owner.
        # Only ids and a flag are printed; the Lead is deleted again.
        lead_id = None
        out = {}
        try:
            body = json.loads(os.environ['COMPAT_PROBE_BODY'])
            created = sf.Lead.create({'LastName': body['lastName'], 'Company': body['company']}, headers={'Sforce-Auto-Assign': 'FALSE'})
            lead_id = created['id']
            row = sf.Lead.get(lead_id)
            out = {'ownerId': row.get('OwnerId'), 'createdById': row.get('CreatedById')}
        except Exception as exc:
            out['error'] = type(exc).__name__
        finally:
            out['deleted'] = False
            if lead_id:
                try:
                    out['deleted'] = sf.Lead.delete(lead_id) == 204
                except Exception as exc:
                    out['error'] = out.get('error') or type(exc).__name__
        # Exit 0 so the parent reads the error type, as --flow-views does.
        print(json.dumps(out))
        return 0
    if sys.argv[1:] == ['--credentials-hidden']:
        # Plan 104: Named and External Credentials are no sObjects, so SOQL
        # and describe of either are refused and the global describe lists
        # neither. The parent passes the run's synthetic marker password; only
        # statuses, error codes, object names and whether the marker was seen
        # are printed, never a response body.
        try:
            marker = json.loads(os.environ['COMPAT_PROBE_BODY'])['marker']
            seen = []

            def refusal(call):
                try:
                    seen.append(json.dumps(call()))
                    return {'refused': False}
                except Exception as exc:
                    content = getattr(exc, 'content', None)
                    seen.append(json.dumps(content))
                    first = content[0] if isinstance(content, list) and content else {}
                    return {'refused': True, 'status': getattr(exc, 'status', None),
                            'errorCode': first.get('errorCode') if isinstance(first, dict) else None}

            out = {}
            for name in ['NamedCredential', 'ExternalCredential']:
                out[name] = {
                    'query': refusal(lambda name=name: sf.query('SELECT Id FROM %s' % name)),
                    'describe': refusal(lambda name=name: getattr(sf, name).describe()),
                }
            listed = sf.describe()
            seen.append(json.dumps(listed))
            out['listed'] = sorted(o['name'] for o in listed['sobjects'] if 'credential' in o['name'].lower())
            out['markerSeen'] = any(marker in text for text in seen)
            print(json.dumps(out))
            return 0
        except Exception as exc:
            # Exit 0 so the parent reads the error type and HTTP status.
            print(json.dumps({'error': type(exc).__name__, 'status': getattr(exc, 'status', None)}))
            return 0
    if sys.argv[1:] in [['--opportunities-query'], ['--campaigns-query']]:
        # Read-only public SOQL probe; the parent checks the returned rows.
        try:
            print(json.dumps(sf.query_all(os.environ['COMPAT_PROBE_QUERY'])))
            return 0
        except Exception as exc:
            print(json.dumps({'error': type(exc).__name__}))
            return 1
    try:
        name = 'SC ' + os.environ['COMPAT_RUN_ID'] + ' python'
        with open(os.environ['COMPAT_PROBE_JOURNAL'], 'a', encoding='utf-8') as journal:
            journal.write(json.dumps({'intent': 'create', 'type': 'Account', 'fields': {'Name': name}}) + '\n')
        row = sf.Account.create({'Name': name})
        record_id = row['id']
        with open(os.environ['COMPAT_PROBE_JOURNAL'], 'a', encoding='utf-8') as journal:
            journal.write(json.dumps({'resource': 'Account:' + record_id}) + '\n')
        result['identities']['account'] = record_id
        before = sf.Account.get(record_id)
        result['assertions'].append({'name': 'Python create/read', 'passed': before['Name'] == name})
        sf.Account.update(record_id, {'Name': 'Python updated'})
        rows = sf.query("SELECT Id,Name FROM Account WHERE Id = '%s'" % record_id)
        result['observations'] = {'records': [{'Id': r['Id'], 'Name': r['Name']} for r in rows['records']]}
        result['assertions'].append({'name': 'Python update/query', 'passed': len(rows['records']) == 1 and rows['records'][0]['Name'] == 'Python updated'})
    except Exception as exc:
        # Deliberately omit raw HTTP/auth exception text. Parent redacts results too.
        result['error'] = type(exc).__name__
    finally:
        if record_id:
            try:
                status = sf.Account.delete(record_id)
                result['cleanup'].append({'resource': 'Account:' + record_id, 'outcome': 'passed' if status == 204 else 'failed'})
            except Exception as exc:
                result['cleanup'].append({'resource': 'Account:' + record_id, 'outcome': 'failed', 'reason': type(exc).__name__})
    result['outcome'] = 'passed' if result['assertions'] and all(a['passed'] for a in result['assertions']) and not result.get('error') and all(c['outcome'] == 'passed' for c in result['cleanup']) else 'failed'
    print(json.dumps(result))
    return 0


if __name__ == '__main__':
    sys.exit(main())
