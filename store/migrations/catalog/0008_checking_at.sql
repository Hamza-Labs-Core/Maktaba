-- store-catalog: when a submission's checks began, for the sweep that ends checks whose
-- report never came (story 54.16 §1). Additive; a row from before has none (`created` stands in).
ALTER TABLE submissions ADD COLUMN checking_at TEXT;
