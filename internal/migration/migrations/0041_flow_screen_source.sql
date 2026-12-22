-- Migration 40 as first merged dropped the 'screen' source that migration 38
-- added. It is corrected in place; this repairs databases that already ran it.
ALTER TABLE sc_flow.interview_failures DROP CONSTRAINT interview_failures_source_check;
ALTER TABLE sc_flow.interview_failures ADD CONSTRAINT interview_failures_source_check
 CHECK (source IN ('api','before-save','after-save','before-delete','scheduled-path','schedule','email-delivery','screen'));
