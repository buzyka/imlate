-- Log of scans that were saved but not (fully) sent to the ERP. There are no
-- foreign keys on purpose: the log must outlive the scans and the visitors.
CREATE TABLE IF NOT EXISTS erp_sync_errors (
    id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    track_id BIGINT NULL,
    visitor_id INT NOT NULL,
    erp_school_id VARCHAR(255) NULL,
    source VARCHAR(16) NOT NULL,
    admin_id CHAR(36) NULL,
    signed_in TINYINT(1) NULL,
    track_time DATETIME NULL,
    error_type VARCHAR(32) NOT NULL,
    period_id INT NULL,
    message TEXT NOT NULL,
    erp_status_code INT NULL,
    erp_response TEXT NULL,
    INDEX idx_erp_sync_errors_created (created_at),
    INDEX idx_erp_sync_errors_visitor_created (visitor_id, created_at),
    INDEX idx_erp_sync_errors_type_created (error_type, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
