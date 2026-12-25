-- +migrate Up
CREATE TABLE games (
    id INT PRIMARY KEY AUTO_INCREMENT,
    category VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL DEFAULT 'waiting'
        CHECK (status IN ('waiting', 'in_progress', 'finished')),
    current_round INT NOT NULL DEFAULT 0,
    round_started_at TIMESTAMP NULL,
    round_ends_at TIMESTAMP NULL,
    winner_id INT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at TIMESTAMP NULL,
    FOREIGN KEY (winner_id) REFERENCES users(id)
);

CREATE TABLE game_questions (
    id INT PRIMARY KEY AUTO_INCREMENT,
    game_id INT NOT NULL,
    question_id INT NOT NULL,
    round_number INT NOT NULL CHECK (round_number > 0),
    UNIQUE (game_id, round_number),
    UNIQUE (game_id, question_id),
    FOREIGN KEY (game_id) REFERENCES games(id),
    FOREIGN KEY (question_id) REFERENCES questions(id)
);

CREATE TABLE players (
    id INT PRIMARY KEY AUTO_INCREMENT,
    game_id INT NOT NULL,
    user_id INT NOT NULL,
    score INT NOT NULL DEFAULT 0,
    UNIQUE (game_id, user_id),
    UNIQUE (game_id, id),
    FOREIGN KEY (game_id) REFERENCES games(id),
    FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE player_answers (
    id INT PRIMARY KEY AUTO_INCREMENT,
    game_id INT NOT NULL,
    player_id INT NOT NULL,
    question_id INT NOT NULL,
    choice TINYINT NOT NULL,
    is_correct BOOLEAN NOT NULL,
    points_awarded INT NOT NULL,
    answered_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (player_id, question_id),
    FOREIGN KEY (game_id, player_id) REFERENCES players(game_id, id),
    FOREIGN KEY (game_id, question_id) REFERENCES game_questions(game_id, question_id),
    FOREIGN KEY (question_id, choice) REFERENCES possible_answers(question_id, choice)
);

-- +migrate Down
DROP TABLE player_answers;
DROP TABLE players;
DROP TABLE game_questions;
DROP TABLE games;
