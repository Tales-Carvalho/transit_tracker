FROM mariadb:lts

ENV GTFS_URL="https://gtfs.edmonton.ca/TMGTFSRealTimeWebService/GTFS/gtfs.zip"

RUN apt-get update &&\
    apt-get install -y curl unzip

# TODO: it would be nice if we could do this as a docker entrypoint initdb script. when
# I tried, I got permission denied in mkdir
RUN mkdir -p /data &&\
    curl -s -o /data/raw.zip $GTFS_URL &&\
    unzip -oq /data/raw.zip -d /data &&\
    rm /data/raw.zip

COPY ./db/schema.sql /docker-entrypoint-initdb.d/01_schema.sql

