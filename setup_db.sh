#!/bin/sh

# This assumes gtfs_user is created and needs no password:
# CREATE USER 'gtfs_user'@'%';
# GRANT ALL PRIVILEGES ON gtfs_ets TO 'gtfs_user'@'%';

GTFS_URL="https://gtfs.edmonton.ca/TMGTFSRealTimeWebService/GTFS/gtfs.zip"

mkdir -p data

wget -N $GTFS_URL -O data/raw.zip -q
unzip -oq data/raw.zip -d data

mariadb -u gtfs_user -e "SOURCE db/schema.sql;"

