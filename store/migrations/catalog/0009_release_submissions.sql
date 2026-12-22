-- store-catalog (story 54.45 §2): how a submission came. 'session' is the console's (a
-- signed-in developer, a factor confirmed again); 'release' is Maktaba's release workflow,
-- each request signed by the publisher's developer key (web/releases.ts).
ALTER TABLE submissions ADD COLUMN channel TEXT NOT NULL DEFAULT 'session' CHECK (channel IN ('session', 'release'));
