-- Retire personal worker/manager logins without deleting historical audit actors.
UPDATE staff_accounts
SET active=false, version=version+1
WHERE account_type='person' AND NOT owner AND active;

DELETE FROM sessions
WHERE user_id IN (SELECT id FROM staff_accounts WHERE account_type='person' AND NOT owner);
