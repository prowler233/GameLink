CREATE TABLE IF NOT EXISTS users (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 username VARCHAR(24) NOT NULL UNIQUE,
 email VARCHAR(254) NOT NULL UNIQUE,
 password_hash VARCHAR(100) NOT NULL,
 role VARCHAR(16) NOT NULL DEFAULT 'user',
 current_room_id CHAR(36) NULL,
 active_ticket_id CHAR(36) NULL,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS games (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 slug VARCHAR(40) NOT NULL UNIQUE,
 name VARCHAR(80) NOT NULL,
 genre VARCHAR(40) NOT NULL,
 description VARCHAR(500) NOT NULL,
 match_size INT NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
 CONSTRAINT chk_match_size CHECK (match_size BETWEEN 2 AND 10)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS rooms (
 id CHAR(36) NOT NULL PRIMARY KEY,
 game_id BIGINT UNSIGNED NOT NULL,
 owner_id BIGINT UNSIGNED NOT NULL,
 name VARCHAR(80) NOT NULL,
 region VARCHAR(16) NOT NULL,
 capacity INT NOT NULL,
 status VARCHAR(16) NOT NULL,
 source VARCHAR(16) NOT NULL,
 created_at DATETIME(3) NOT NULL,
 updated_at DATETIME(3) NOT NULL,
 INDEX idx_rooms_lobby (game_id,status,created_at),
 FOREIGN KEY (game_id) REFERENCES games(id),
 FOREIGN KEY (owner_id) REFERENCES users(id),
 CONSTRAINT chk_room_capacity CHECK (capacity BETWEEN 2 AND 10),
 CONSTRAINT chk_room_status CHECK (status IN ('open','in_progress','completed','closed'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS room_members (
 room_id CHAR(36) NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 ready BOOLEAN NOT NULL DEFAULT FALSE,
 joined_at DATETIME(3) NOT NULL,
 PRIMARY KEY (room_id,user_id),
 FOREIGN KEY (room_id) REFERENCES rooms(id),
 FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS tickets (
 id CHAR(36) NOT NULL PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 game_id BIGINT UNSIGNED NOT NULL,
 region VARCHAR(16) NOT NULL,
 rating INT NOT NULL,
 status VARCHAR(16) NOT NULL,
 room_id CHAR(36) NULL,
 created_at DATETIME(3) NOT NULL,
 expires_at DATETIME(3) NOT NULL,
 INDEX idx_tickets_queue (status,created_at),
 INDEX idx_tickets_user (user_id,created_at),
 FOREIGN KEY (user_id) REFERENCES users(id),
 FOREIGN KEY (game_id) REFERENCES games(id),
 FOREIGN KEY (room_id) REFERENCES rooms(id),
 CONSTRAINT chk_ticket_status CHECK (status IN ('queued','matched','canceled','expired'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS messages (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 room_id CHAR(36) NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 client_id CHAR(36) NOT NULL,
 content VARCHAR(1000) NOT NULL,
 created_at DATETIME(3) NOT NULL,
 UNIQUE KEY uq_message_retry (room_id,user_id,client_id),
 INDEX idx_message_history (room_id,id),
 FOREIGN KEY (room_id) REFERENCES rooms(id),
 FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS game_stats (
 game_id BIGINT UNSIGNED NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 score INT NOT NULL DEFAULT 0,
 wins INT NOT NULL DEFAULT 0,
 played INT NOT NULL DEFAULT 0,
 PRIMARY KEY (game_id,user_id),
 INDEX idx_rank (game_id,score,user_id),
 FOREIGN KEY (game_id) REFERENCES games(id),
 FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS score_entries (
 room_id CHAR(36) NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 game_id BIGINT UNSIGNED NOT NULL,
 points INT NOT NULL,
 won BOOLEAN NOT NULL,
 created_at DATETIME(3) NOT NULL,
 PRIMARY KEY (room_id,user_id),
 FOREIGN KEY (room_id) REFERENCES rooms(id),
 FOREIGN KEY (user_id) REFERENCES users(id),
 FOREIGN KEY (game_id) REFERENCES games(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS outbox (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 event_id CHAR(36) NOT NULL UNIQUE,
 type VARCHAR(64) NOT NULL,
 targets TEXT NOT NULL,
 payload MEDIUMTEXT NOT NULL,
 created_at DATETIME(3) NOT NULL,
 delivered_at DATETIME(3) NULL,
 INDEX idx_outbox_pending (delivered_at,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
