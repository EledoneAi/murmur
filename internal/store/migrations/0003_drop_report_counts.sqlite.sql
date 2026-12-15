-- The hub no longer counts a weekly report or pings a team chat: what it kept for them goes (the weeks' counts, the
-- day's collisions, the waits the chat heard of, the last report posted).
DELETE FROM kv WHERE key LIKE 'stats/%' OR key LIKE 'chat/%';
