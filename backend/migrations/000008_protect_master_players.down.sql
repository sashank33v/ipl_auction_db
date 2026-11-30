DROP TRIGGER IF EXISTS protect_master_players_trigger
ON public.players;

DROP FUNCTION IF EXISTS public.protect_master_players();
