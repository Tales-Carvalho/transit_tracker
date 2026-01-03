CREATE DATABASE IF NOT EXISTS gtfs_db;

USE gtfs_db;

DROP TABLE IF EXISTS `calendar_dates`;
DROP TABLE IF EXISTS `stop_times`;
DROP TABLE IF EXISTS `trips`;

CREATE TABLE `calendar_dates` (
    service_id VARCHAR(255) NOT NULL,
    `date` VARCHAR(255) NOT NULL,
    exception_type INT NOT NULL
);

CREATE TABLE `stop_times` (
    trip_id VARCHAR(255) NOT NULL,
    arrival_time VARCHAR(255) NOT NULL,
    departure_time VARCHAR(255) NOT NULL,
    stop_id VARCHAR(255) NOT NULL,
    stop_sequence INT NOT NULL,
    stop_headsign VARCHAR(255) NOT NULL,
    pickup_type INT NOT NULL,
    drop_off_type INT NOT NULL,
    timepoint INT NOT NULL
);

CREATE TABLE `trips` (
    route_id VARCHAR(255) NOT NULL,
    service_id VARCHAR(255) NOT NULL,
    trip_id VARCHAR(255) NOT NULL PRIMARY KEY,
    trip_headsign VARCHAR(255) NOT NULL,
    direction_id INT NOT NULL,
    block_id VARCHAR(255) NOT NULL,
    shape_id VARCHAR(255) NOT NULL,
    wheelchair_accessible INT NOT NULL,
    bikes_allowed INT NOT NULL
);

LOAD DATA LOCAL INFILE 'data/calendar_dates.txt' INTO TABLE calendar_dates FIELDS TERMINATED BY ',' IGNORE 1 LINES;
LOAD DATA LOCAL INFILE 'data/stop_times.txt' INTO TABLE stop_times FIELDS TERMINATED BY ',' IGNORE 1 LINES;
LOAD DATA LOCAL INFILE 'data/trips.txt' INTO TABLE trips FIELDS TERMINATED BY ',' IGNORE 1 LINES;

