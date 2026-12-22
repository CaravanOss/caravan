-- The last operation of each application with its steps, as its agent
-- reported it, in the JSON form of caravan.v1.Operation. It carries the
-- result of a dry run, which changes nothing else.

-- +goose Up
ALTER TABLE application_status ADD COLUMN operation jsonb;

-- +goose Down
ALTER TABLE application_status DROP COLUMN operation;
