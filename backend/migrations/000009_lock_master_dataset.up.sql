CREATE OR REPLACE FUNCTION public.protect_master_players()
RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
AS $$
BEGIN
    RAISE EXCEPTION
        'Master player dataset is permanently locked'
        USING ERRCODE = 'P7501';
    RETURN NULL;
END;
$$;
