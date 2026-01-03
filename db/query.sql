-- name: GetDayTimetableOfBus :many
SELECT `trips`.trip_id, route_id, `departure_stop_times`.departure_time, `arrival_stop_times`.arrival_time
FROM `trips`
INNER JOIN `stop_times` AS `departure_stop_times`
ON `trips`.trip_id = `departure_stop_times`.trip_id
INNER JOIN `stop_times` AS `arrival_stop_times`
ON `trips`.trip_id = `arrival_stop_times`.trip_id
INNER JOIN `calendar_dates` ON `trips`.service_id = `calendar_dates`.service_id
WHERE `departure_stop_times`.stop_id = sqlc.arg(departure_stop_id)
AND `arrival_stop_times`.stop_id = sqlc.arg(arrival_stop_id)
AND `trips`.route_id = ?
AND `calendar_dates`.date = ?
ORDER BY `departure_stop_times`.departure_time ASC;

