-- Execute as database owner with psql -v analytics_role=YOUR_RESTRICTED_ROLE.
-- The role must be a dedicated LOGIN with no inherited or granted privileged roles.
\set ON_ERROR_STOP on
BEGIN;
GRANT USAGE ON SCHEMA public, arena_analytics TO :"analytics_role";
GRANT SELECT ON arena_analytics.schema_version, arena_analytics.analytics_activity_meta TO :"analytics_role";
GRANT SELECT, INSERT, UPDATE, DELETE ON arena_analytics.analytics_user_activity, arena_analytics.analytics_presence_samples TO :"analytics_role";
GRANT SELECT (id,created_at) ON public.users TO :"analytics_role";
GRANT SELECT (user_id,created_at,last_used_at,expires_at,revoked_at) ON public.sessions TO :"analytics_role";
GRANT SELECT (id,status,created_at) ON public.rooms TO :"analytics_role";
GRANT SELECT (id,user_id,room_id,joined_at) ON public.room_participants TO :"analytics_role";
GRANT SELECT (id,room_id,status,started_at,completed_at) ON public.auctions TO :"analytics_role";
GRANT SELECT (id,room_id,team_id,created_at,bid_amount) ON public.bids TO :"analytics_role";
GRANT SELECT (id,room_id,participant_id,franchise_code,created_at) ON public.teams TO :"analytics_role";
GRANT SELECT (id,room_id,team_id,room_player_id,purchase_price,acquired_at) ON public.squads TO :"analytics_role";
GRANT SELECT (id,room_id,player_id) ON public.room_players TO :"analytics_role";
GRANT SELECT (id,full_name,country,role) ON public.players TO :"analytics_role";
GRANT SELECT (room_id,event_type,payload,created_at) ON public.auction_events TO :"analytics_role";
GRANT SELECT (room_id,team_id,nominated_at) ON public.unsold_nominations TO :"analytics_role";
GRANT SELECT (status) ON public.outbox_events TO :"analytics_role";
COMMIT;
