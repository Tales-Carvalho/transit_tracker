// TODO: show time of departure alongside with time left
// also: adjust padding in parenthesis (pad outside instead of inside)
// TODO: show header of columns
// TODO: add time to walk to destination in arrival time
// TODO: api to weather

async function updateNextBuses() {
	try {
		const now = new Date()
		const response = await fetch("/next_buses", {
			// body: JSON.stringify({
			// 	currentTimeUnix: Math.floor(now / 1000),
			// 	numBuses: 3,
			// 	minimumTimeLeftMin: 7,
			// }),
		})
		const data = await response.json()
		const divElement = document.getElementById("next-buses")
		divElement.innerHTML = ""
		const headerRow = document.createElement("div")
		headerRow.classList.add("content-row")
		const headerContents = [
			"bus    ",
			"departure",
			"arrival",
		]
		for (content of headerContents) {
			const d = document.createElement("div")
			d.innerHTML = content
			headerRow.appendChild(d)
		}
		divElement.appendChild(headerRow)
		for (dataEntry of data) {
			const row = document.createElement("div")
			row.classList.add("content-row")
			const routeIdFormatted = String(dataEntry.RouteID).padEnd(6)
			const departureTime = new Date(dataEntry.DepartureTimeUnix * 1000)
			const timeToDeparture = dataEntry.DepartureTimeUnix - now.getTime() / 1000
			const minToDeparture = Math.round(timeToDeparture / 60)
			const departureLastUpdatedTime = new Date(dataEntry.DepartureLastUpdateUnix * 1000)
			const departureLastUpdatedDelta = (now - departureLastUpdatedTime) / 1000
			let departureApprox = " "
			if (departureLastUpdatedDelta > 120) {
				departureApprox = "~"
			}
			const departureFormatted = `${departureApprox}${String(departureTime.getHours()).padStart(2, "0")}:${String(departureTime.getMinutes()).padStart(2, "0")}`
			const timeToDepartureFormatted = `(${departureApprox}${minToDeparture}min )`
			const arrivalTime = new Date(dataEntry.ArrivalTimeUnix * 1000)
			const arrivalLastUpdatedTime = new Date(dataEntry.ArrivalLastUpdateUnix * 1000)
			const arrivalLastUpdatedDelta = (now - arrivalLastUpdatedTime) / 1000
			let arrivalApprox = " "
			if (arrivalLastUpdatedDelta > 120) {
				arrivalApprox = "~"
			}
			const arrivalFormatted = `${arrivalApprox}${String(arrivalTime.getHours()).padStart(2, "0")}:${String(arrivalTime.getMinutes()).padStart(2, "0")}`
			const contents = [
				routeIdFormatted,
				`${departureFormatted} ${timeToDepartureFormatted}`,
				arrivalFormatted,
			]
			for (content of contents) {
				const d = document.createElement("div")
				d.innerHTML = content
				row.appendChild(d)
			}
			divElement.appendChild(row)
		}
	}
	catch (error) {
		console.error(error)
	}
}

function updateCurrentTime() {
	const now = new Date()
	const nowFormatted = `${String(now.getHours()).padStart(2, "0")}:${String(now.getMinutes()).padStart(2, "0")}`
	const divElement = document.getElementById("current-time")
	divElement.innerHTML = nowFormatted
}

async function updateAll() {
	await updateNextBuses()
	updateCurrentTime()
}

updateAll()
setInterval(updateAll, 5000)
