-- +migrate Up
CREATE TABLE question_generation_runs (
    run_date DATE PRIMARY KEY,
    requests INT NOT NULL DEFAULT 0
);

CREATE TABLE question_generation_log (
    prompt_hash BINARY(32) PRIMARY KEY,
    question_id INT NOT NULL UNIQUE,
    run_date DATE NOT NULL,
    FOREIGN KEY (question_id) REFERENCES questions(id),
    FOREIGN KEY (run_date) REFERENCES question_generation_runs(run_date)
);

-- +migrate Down
DROP TABLE question_generation_log;
DROP TABLE question_generation_runs;
