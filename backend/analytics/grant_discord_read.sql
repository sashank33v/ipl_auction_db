\set ON_ERROR_STOP on
BEGIN;
GRANT SELECT (active) ON public.discord6i_links TO :"analytics_role";
GRANT SELECT (state) ON public.discord6i_slots TO :"analytics_role";
GRANT SELECT (archived_at) ON public.discord6i_history TO :"analytics_role";
GRANT SELECT (delivered_at) ON public.discord6i_event_queue TO :"analytics_role";
COMMIT;
