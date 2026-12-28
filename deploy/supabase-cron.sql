-- Calls the application every minute so tasks and reminders run.
-- Run in the Supabase SQL Editor after replacing both values in capitals:
--   YOUR_APP          the production domain on Vercel
--   YOUR_CRON_SECRET  the same value as CRON_SECRET on Vercel
-- Running it again with new values updates the job.

CREATE EXTENSION IF NOT EXISTS pg_cron;
CREATE EXTENSION IF NOT EXISTS pg_net;

-- The secret is kept encrypted in Vault instead of in the job text.
DELETE FROM vault.secrets WHERE name = 'dino_cron_secret';
SELECT vault.create_secret('YOUR_CRON_SECRET', 'dino_cron_secret');

SELECT cron.schedule(
    'dino-cron-tick',
    '* * * * *',
    $$
    SELECT net.http_post(
        url := 'https://YOUR_APP.vercel.app/cron/tick',
        headers := jsonb_build_object(
            'Authorization',
            'Bearer ' || (SELECT decrypted_secret FROM vault.decrypted_secrets WHERE name = 'dino_cron_secret')
        ),
        timeout_milliseconds := 55000
    );
    $$
);

-- Check recent responses (status_code should be 200):
--   SELECT created, status_code, error_msg FROM net._http_response ORDER BY created DESC LIMIT 5;
-- Stop the job:
--   SELECT cron.unschedule('dino-cron-tick');
