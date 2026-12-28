-- H1-11: per-(rule, sensor) cursor for gps rules so a restart resumes exactly
-- where the previous committed step ended. cursor_xid is the highest inserting
-- transaction id already processed; rows below the snapshot xmin are final.
-- Compatibility: compatible (new column only).

set role app_owner;

alter table rule_state add column cursor_xid bigint;

reset role;
