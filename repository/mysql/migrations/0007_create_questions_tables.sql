-- +migrate Up
CREATE TABLE questions (
    id INT PRIMARY KEY AUTO_INCREMENT,
    category VARCHAR(64) NOT NULL,
    difficulty TINYINT NOT NULL CHECK (difficulty BETWEEN 1 AND 3),
    content TEXT NOT NULL,
    correct_choice TINYINT NOT NULL CHECK (correct_choice BETWEEN 1 AND 4),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    INDEX (category)
);

CREATE TABLE possible_answers (
    id INT PRIMARY KEY AUTO_INCREMENT,
    question_id INT NOT NULL,
    choice TINYINT NOT NULL CHECK (choice BETWEEN 1 AND 4),
    content VARCHAR(512) NOT NULL,
    UNIQUE (question_id, choice),
    FOREIGN KEY (question_id) REFERENCES questions(id)
);

-- +migrate Down
DROP TABLE possible_answers;
DROP TABLE questions;
