-- Plan 87: a before-delete flow's failure is its own source in the failure log.
ALTER TABLE sc_flow.interview_failures DROP CONSTRAINT interview_failures_source_check;
ALTER TABLE sc_flow.interview_failures ADD CONSTRAINT interview_failures_source_check
 CHECK (source IN ('api','before-save','after-save','before-delete','scheduled-path','schedule','email-delivery','screen'));
