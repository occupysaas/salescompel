package load

import (
	"maps"
	"strings"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/files"
	"salescompel/internal/records"
)

var (
	deltaDoc  = sfID("069000000000Dc1")
	deltaV1   = sfID("068000000000V01")
	deltaLink = sfID("06A000000000Lk1")
	deltaAtt  = sfID("00P000000000At1")
)

func fileBase(t *testing.T, data map[string]string) (*testTenant, *bundle.Input) {
	t.Helper()
	tt := newTestTenant(t)
	records.SetBlobStore(files.NewPostgres(tt.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
	data["Account"] = "Id,Name\n" + fAcct + ",Acme\n"
	return tt, tt.loadedBase(data)
}

func attachmentData(body string) map[string]string {
	return map[string]string{
		"Attachment":            "Id,ParentId,Name,SalesCompelFileSha256\n" + deltaAtt + "," + fAcct + ",a.txt," + shaHex(body) + "\n",
		"files/" + shaHex(body): body,
	}
}

func versionData(id, number, title, body string) map[string]string {
	return map[string]string{
		"ContentVersion": "Id,ContentDocumentId,VersionNumber,Title,PathOnClient,SalesCompelFileSha256\n" +
			id + "," + deltaDoc + "," + number + "," + title + ",doc.txt," + shaHex(body) + "\n",
		"files/" + shaHex(body): body,
	}
}

func linkCSV(id, share string) string {
	return "Id,ContentDocumentId,LinkedEntityId,ShareType,Visibility\n" + id + "," + deltaDoc + "," + fAcct + "," + share + ",AllUsers\n"
}

func TestDeltaAttachmentBodyChanged(t *testing.T) {
	tt, base := fileBase(t, attachmentData("one"))
	in := deltaInput(t, base, attachmentData("second"), nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.count(`SELECT count(*) FROM public.attachments a JOIN sc_files.blobs b
		ON b.tenant_id=a.tenant_id AND b.sha256=a.blob_sha256
		JOIN sc_load.id_map m ON m.tenant_id=a.tenant_id AND m.target_id=a.id
		WHERE a.tenant_id=$1 AND a.id=$2 AND a.blob_sha256=$3 AND a.body_length=6 AND b.size=6
		AND m.written_at=a.system_modstamp`, deltaAtt, shaHex("second")) != 1 {
		t.Fatal("attachment did not point to the new six-byte blob with an updated stamp")
	}
	if tt.filesStep(l, "Attachment").Updated != 1 {
		t.Fatal("missing attachment update")
	}
	repeat := tt.runDelta(deltaInput(t, in, attachmentData("second"), nil, nil), Options{}, 0)
	if tt.filesStep(repeat, "Attachment").Unchanged != 1 {
		t.Fatal("overlap body was not unchanged")
	}
}

func TestDeltaNewContentVersion(t *testing.T) {
	tt, base := fileBase(t, versionData(deltaV1, "1", "Doc", "one"))
	v2 := sfID("068000000000V02")
	l := tt.runDelta(deltaInput(t, base, versionData(v2, "2", "Doc", "two"), nil, nil), Options{}, 0)
	if tt.filesStep(l, "ContentVersion").Loaded != 1 ||
		tt.count(`SELECT count(*) FROM public.content_documents d
			JOIN public.content_versions v ON v.tenant_id=d.tenant_id AND v.content_document_id=d.id
			WHERE d.tenant_id=$1 AND d.id=$2 AND d.latest_published_version_id=$3 AND
			((v.id=$3 AND v.version_number='2' AND v.is_latest AND v.blob_sha256=$4)
			OR (v.id=$5 AND v.version_number='1' AND NOT v.is_latest AND v.blob_sha256=$6))`,
			deltaDoc, v2, shaHex("two"), deltaV1, shaHex("one")) != 2 {
		t.Fatal("expected the old version and a new latest version on the same document")
	}
}

func TestDeltaNewLinkOldDocument(t *testing.T) {
	tt, base := fileBase(t, versionData(deltaV1, "1", "Doc", "one"))
	in := deltaInput(t, base, map[string]string{"ContentDocumentLink": linkCSV(deltaLink, "V")}, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.filesStep(l, "ContentDocumentLink").Loaded != 1 ||
		tt.count(`SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND id=$2
			AND content_document_id=$3 AND linked_entity_id=$4`, deltaLink, deltaDoc, fAcct) != 1 {
		t.Fatal("new link to the base document was not inserted")
	}
}

func TestDeltaLinkDeleted(t *testing.T) {
	data := versionData(deltaV1, "1", "Doc", "one")
	data["ContentDocumentLink"] = linkCSV(deltaLink, "V")
	tt, base := fileBase(t, data)
	// A replacement for the same pair would bind to the old link if files ran first.
	next := sfID("06A000000000Lk2")
	in := deltaInput(t, base, map[string]string{"ContentDocumentLink": linkCSV(next, "C")},
		map[string]string{"ContentDocumentLink": deletedCSV(deltaLink)}, nil)
	l := tt.runDelta(in, Options{}, 0)
	if k, _, _ := tt.outcome(l, "ContentDocumentLink", -1); k != "deleted" ||
		tt.count("SELECT count(*) FROM sc_bin.content_document_links WHERE tenant_id=$1 AND id=$2", deltaLink) != 1 ||
		tt.text("SELECT id FROM public.content_document_links WHERE tenant_id=$1") != next {
		t.Fatal("expected the old link in the bin and only its replacement live")
	}
}

func TestDeltaMappedVersionAndLink(t *testing.T) {
	data := versionData(deltaV1, "1", "Doc", "one")
	data["ContentDocumentLink"] = linkCSV(deltaLink, "V")
	tt, base := fileBase(t, data)
	changes := versionData(deltaV1, "1", "Revised", "one")
	changes["ContentDocumentLink"] = linkCSV(deltaLink, "C")
	in := deltaInput(t, base, changes, nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.filesStep(l, "ContentVersion").Updated != 1 ||
		tt.count(`SELECT count(*) FROM public.content_versions WHERE tenant_id=$1 AND id=$2
			AND title='Revised' AND version_number='1' AND blob_sha256=$3`, deltaV1, shaHex("one")) != 1 {
		t.Error("mapped version did not update in place")
	}
	if tt.filesStep(l, "ContentDocumentLink").Updated != 1 ||
		tt.text("SELECT share_type FROM public.content_document_links WHERE tenant_id=$1 AND id=$2", deltaLink) != "C" {
		t.Error("mapped link did not update in place")
	}
	repeat := tt.runDelta(deltaInput(t, in, changes, nil, nil), Options{}, 0)
	for _, obj := range []string{"ContentVersion", "ContentDocumentLink"} {
		if tt.filesStep(repeat, obj).Unchanged != 1 {
			t.Errorf("%s repeat was not unchanged", obj)
		}
	}
}

func TestDeltaFileConflictRetry(t *testing.T) {
	data := attachmentData("one")
	maps.Copy(data, versionData(deltaV1, "1", "Doc", "one"))
	tt, base := fileBase(t, data)
	tt.exec("UPDATE public.attachments SET system_modstamp=now(),name='local.txt' WHERE tenant_id=$1", tt.tenant)
	changes := attachmentData("second")
	maps.Copy(changes, versionData(deltaV1, "1", "Revised", "one"))
	in := deltaInput(t, base, changes, nil, nil)
	l := tt.runDelta(in, Options{}, 4)
	if k, c, f := tt.outcome(l, "Attachment", 1); k != "skipped" || c != "delta-conflict-kept" || f != "Body,Name" ||
		tt.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1 AND sha256=$2", shaHex("second")) != 0 {
		t.Fatalf("expected a kept edit without the new blob: %s %s %s", k, c, f)
	}
	tt.exec("UPDATE public.content_versions SET system_modstamp=now(),title='Local' WHERE tenant_id=$1", tt.tenant)
	retry := tt.runDelta(in, Options{OnConflict: "overwrite"}, 0)
	if k, c, f := tt.outcome(retry, "Attachment", 1); k != "updated" || c != "delta-conflict-overwritten" || f != "Body,Name" ||
		tt.text("SELECT blob_sha256 FROM public.attachments WHERE tenant_id=$1") != shaHex("second") ||
		tt.filesStep(retry, "ContentVersion").Unchanged != 1 || tt.text("SELECT title FROM public.content_versions WHERE tenant_id=$1") != "Local" {
		t.Fatalf("expected only the kept attachment to be overwritten: %s %s %s", k, c, f)
	}
}

func TestDeltaAttachmentRestoreAndPurge(t *testing.T) {
	tt, base := fileBase(t, attachmentData("one"))
	tt.deleteAsLoad("Attachment", deltaAtt)
	in := deltaInput(t, base, attachmentData("two"), nil, nil)
	l := tt.runDelta(in, Options{}, 0)
	if tt.filesStep(l, "Attachment").Restored != 1 ||
		tt.text("SELECT blob_sha256 FROM public.attachments WHERE tenant_id=$1 AND id=$2", deltaAtt) != shaHex("two") {
		t.Fatal("expected a restored attachment with the new body")
	}
	tt.deleteRecord("Attachment", deltaAtt)
	tt.exec("DELETE FROM sc_bin.attachments WHERE tenant_id=$1 AND id=$2", tt.tenant, deltaAtt)
	after := tt.runDelta(deltaInput(t, in, attachmentData("three"), nil, nil), Options{}, 0)
	if tt.filesStep(after, "Attachment").Loaded != 1 ||
		tt.count(`SELECT count(*) FROM public.attachments a JOIN sc_load.id_map m ON m.tenant_id=a.tenant_id AND m.target_id=a.id
			WHERE a.tenant_id=$1 AND a.id=$2 AND a.blob_sha256=$3 AND m.run_id=$4`, deltaAtt, shaHex("three"), after.run.ID) != 1 {
		t.Fatal("purged attachment did not reuse its target mapping")
	}
}

func TestDeltaAttachmentMetadataOnly(t *testing.T) {
	tt, base := fileBase(t, attachmentData("one"))
	// No call to the blob store should be necessary for either write.
	records.SetBlobStore(nil)
	for _, kind := range []string{"updated", "restored"} {
		if kind == "restored" {
			tt.deleteAsLoad("Attachment", deltaAtt)
		}
		data := attachmentData("one")
		data["Attachment"] = strings.Replace(data["Attachment"], "a.txt", kind+".txt", 1)
		in := deltaInput(t, base, data, nil, nil)
		l := tt.runDelta(in, Options{}, 0)
		if got, _, _ := tt.outcome(l, "Attachment", 1); got != kind ||
			tt.count("SELECT count(*) FROM public.attachments WHERE tenant_id=$1 AND name=$2 AND blob_sha256=$3", kind+".txt", shaHex("one")) != 1 {
			t.Fatalf("expected %s with the original blob, got %s", kind, got)
		}
		base = in
	}
}

func TestDeltaFileSortedRetry(t *testing.T) {
	v2 := sfID("068000000000V02")
	versions := func(title string) map[string]string {
		data := versionData(v2, "2", title, "two")
		first := versionData(deltaV1, "1", title, "one")
		_, row, _ := strings.Cut(first["ContentVersion"], "\n")
		data["ContentVersion"] += row
		data["files/"+shaHex("one")] = "one"
		return data
	}
	tt, base := fileBase(t, versions("Doc"))
	edit := func(id string) {
		tt.exec("UPDATE public.content_versions SET system_modstamp=now(),title='Local' WHERE tenant_id=$1 AND id=$2", tt.tenant, id)
	}
	edit(deltaV1)
	in := deltaInput(t, base, versions("Revised"), nil, nil)
	l := tt.runDelta(in, Options{Chunk: 1}, 4)
	if _, c, f := tt.outcome(l, "ContentVersion", 2); c != "delta-conflict-kept" || f != "Title" {
		t.Fatal(c, f)
	}
	edit(v2)
	retry := tt.runDelta(in, Options{OnConflict: "overwrite", Chunk: 1}, 0)
	if tt.filesStep(retry, "ContentVersion").Updated != 1 ||
		tt.text("SELECT title FROM public.content_versions WHERE tenant_id=$1 AND id=$2", deltaV1) != "Revised" ||
		tt.text("SELECT title FROM public.content_versions WHERE tenant_id=$1 AND id=$2", v2) != "Local" {
		t.Fatal("retry did not use the kept CSV row number")
	}
}

func TestDeltaAttachmentCorruptRestore(t *testing.T) {
	tt, base := fileBase(t, attachmentData("one"))
	tt.deleteAsLoad("Attachment", deltaAtt)
	data := attachmentData("two")
	data["files/"+shaHex("bad")] = "bad"
	in := deltaInput(t, base, data, nil, nil)
	in.Binaries[shaHex("two")] = in.Binaries[shaHex("bad")]
	l := tt.runDelta(in, Options{}, 4)
	if k, c, _ := tt.outcome(l, "Attachment", 1); k != "failed" || c != "file-corrupt" ||
		tt.count("SELECT count(*) FROM public.attachments WHERE tenant_id=$1") != 0 ||
		tt.text("SELECT blob_sha256 FROM sc_bin.attachments WHERE tenant_id=$1 AND id=$2", deltaAtt) != shaHex("one") ||
		tt.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1") != 1 {
		t.Fatalf("bad replacement did not roll back the restore and blob: %s %s", k, c)
	}
}
