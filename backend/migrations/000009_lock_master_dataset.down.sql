CREATE OR REPLACE FUNCTION public.protect_master_players()
RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
AS $$
BEGIN
    -- Prevent stale transaction snapshots from bypassing the check.
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION
            'Master player writes require READ COMMITTED isolation'
            USING ERRCODE = 'P7502';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM public.rooms
        WHERE status = 'IN_PROGRESS'
    ) THEN
        RAISE EXCEPTION
            'Master player data is locked during active auctions'
            USING ERRCODE = 'P7501';
    END IF;

    RETURN NULL;
END;
$$;
