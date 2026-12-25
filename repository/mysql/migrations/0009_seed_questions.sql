-- +migrate Up
INSERT INTO questions (id, category, difficulty, content, correct_choice) VALUES
    (1, 'tech', 1, 'Which number system uses only zeros and ones?', 1),
    (2, 'tech', 1, 'Which language styles web pages?', 2),
    (3, 'tech', 1, 'How many bits are in a byte?', 3),
    (4, 'tech', 2, 'Which data structure follows first in, first out?', 4),
    (5, 'tech', 2, 'Which protocol resolves domain names to IP addresses?', 2),
    (6, 'history', 1, 'Which civilization built Machu Picchu?', 3),
    (7, 'history', 1, 'When did World War II end?', 1),
    (8, 'history', 1, 'Which city was buried by Vesuvius in 79 CE?', 4),
    (9, 'history', 2, 'Who first walked on the Moon?', 2),
    (10, 'history', 2, 'Which document was sealed by King John in 1215?', 1),
    (11, 'sports', 1, 'How many points is a basketball free throw worth?', 2),
    (12, 'sports', 1, 'Which sport uses a shuttlecock?', 4),
    (13, 'sports', 1, 'How many rings are on the Olympic flag?', 1),
    (14, 'sports', 2, 'Which surface is used at Wimbledon?', 3),
    (15, 'sports', 2, 'How many players make up a full soccer team on the field?', 4);

INSERT INTO possible_answers (question_id, choice, content) VALUES
    (1, 1, 'Binary'),
    (1, 2, 'Decimal'),
    (1, 3, 'Octal'),
    (1, 4, 'Hexadecimal'),

    (2, 1, 'HTML'),
    (2, 2, 'CSS'),
    (2, 3, 'SQL'),
    (2, 4, 'Go'),

    (3, 1, '2'),
    (3, 2, '4'),
    (3, 3, '8'),
    (3, 4, '16'),

    (4, 1, 'Stack'),
    (4, 2, 'Tree'),
    (4, 3, 'Heap'),
    (4, 4, 'Queue'),

    (5, 1, 'SMTP'),
    (5, 2, 'DNS'),
    (5, 3, 'FTP'),
    (5, 4, 'SSH'),

    (6, 1, 'Maya'),
    (6, 2, 'Roman'),
    (6, 3, 'Inca'),
    (6, 4, 'Aztec'),

    (7, 1, '1945'),
    (7, 2, '1918'),
    (7, 3, '1939'),
    (7, 4, '1950'),

    (8, 1, 'Athens'),
    (8, 2, 'Carthage'),
    (8, 3, 'Sparta'),
    (8, 4, 'Pompeii'),

    (9, 1, 'Buzz Aldrin'),
    (9, 2, 'Neil Armstrong'),
    (9, 3, 'Yuri Gagarin'),
    (9, 4, 'John Glenn'),

    (10, 1, 'Magna Carta'),
    (10, 2, 'Bill of Rights'),
    (10, 3, 'Treaty of Paris'),
    (10, 4, 'Domesday Book'),

    (11, 1, 'Three'),
    (11, 2, 'One'),
    (11, 3, 'Two'),
    (11, 4, 'Four'),

    (12, 1, 'Tennis'),
    (12, 2, 'Squash'),
    (12, 3, 'Volleyball'),
    (12, 4, 'Badminton'),

    (13, 1, 'Five'),
    (13, 2, 'Four'),
    (13, 3, 'Six'),
    (13, 4, 'Seven'),

    (14, 1, 'Clay'),
    (14, 2, 'Carpet'),
    (14, 3, 'Grass'),
    (14, 4, 'Concrete'),

    (15, 1, 'Nine'),
    (15, 2, 'Ten'),
    (15, 3, 'Twelve'),
    (15, 4, 'Eleven');

-- +migrate Down
DELETE FROM possible_answers WHERE question_id BETWEEN 1 AND 15;
DELETE FROM questions WHERE id BETWEEN 1 AND 15;
