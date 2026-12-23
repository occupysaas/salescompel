-- A single email with large attachments is sent by the mail workers, outside
-- its request (issue 178).
ALTER TABLE sc_flow.email_outbox DROP CONSTRAINT email_outbox_kind_check;
ALTER TABLE sc_flow.email_outbox
 ADD CONSTRAINT email_outbox_kind_check CHECK (kind IN ('action','error','list','single'));
