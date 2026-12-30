// Where the API is: ?api=http://... in the page address, otherwise config.js that npm run upload writes.
const API_URL = (new URLSearchParams(location.search).get("api") ?? window.EV_CONFIG?.apiUrl ?? "").replace(/\/+$/, "");
const SERBIA_CENTER = [44.0165, 21.0059];
const NA = "N/A";
const COLORS = { verified: "#1f8a4c", unverified: "#e07b12", point: "#6a3fb5" };

const $ = (selector) => document.querySelector(selector);
const status = $("#status");
const townInput = $("#town");
const townList = $("#town-list");
const details = $("#details");
const detailsBody = $("#details-body");
const nearby = $("#nearby");
const nearbyList = $("#nearby-list");
const nearbySummary = $("#nearby-summary");
const radiusSelect = $("#radius");

// What the map shows now: a town as the user wrote it, or null for all of Serbia. The filters reload it.
let current = townInput.value;
// Only the answer to the last request is shown, even if an older one arrives after it.
let lastRequest = 0;
// "Punjači u blizini": the point the user put on the map (L.LatLng), or null.
let point = null;

// ---------- the map ----------

// The map of Serbia, with OpenStreetMap tiles. The markers go into a cluster group: close markers
// become one circle with their number, which splits up as you zoom in ("Grupisanje markera").
const map = L.map("map").setView(SERBIA_CENTER, 7);
L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
  maxZoom: 19,
  attribution: "&copy; OpenStreetMap contributors",
}).addTo(map);
const markers = L.markerClusterGroup({ showCoverageOnHover: false, maxClusterRadius: 45 }).addTo(map);
// The markers on the map by chargerId, so a click in the list of nearby chargers can open one.
const markerById = new Map();
// The point and the circle of "Punjači u blizini".
const pointLayer = L.layerGroup().addTo(map);

// A pin with a lightning bolt, in the color of the charger's state ("Boja markera").
const pinSvg = (color) =>
  `<svg viewBox="0 0 26 38" width="26" height="38" aria-hidden="true">
     <path d="M13 1C6.4 1 1 6.3 1 12.9 1 22 13 37 13 37s12-15 12-24.1C25 6.3 19.6 1 13 1z" fill="${color}" stroke="#fff" stroke-width="2"/>
     <path d="M14.6 5.5 8 14.6h4.3l-1.4 7.9 6.9-9.6h-4.4z" fill="#fff"/>
   </svg>`;
const pinIcon = (color) =>
  L.divIcon({ className: "pin", html: pinSvg(color), iconSize: [26, 38], iconAnchor: [13, 37], popupAnchor: [0, -32] });
const ICONS = { true: pinIcon(COLORS.verified), false: pinIcon(COLORS.unverified) };

// The legend that explains the colors.
const legend = L.control({ position: "bottomright" });
legend.onAdd = () => {
  const box = L.DomUtil.create("div", "legend");
  box.innerHTML = `
    <strong>Legenda</strong>
    <div>${pinSvg(COLORS.verified)} Verifikovan punjač</div>
    <div>${pinSvg(COLORS.unverified)} Nije verifikovan</div>
    <div><span class="legend-cluster">5</span> Grupa punjača: uveličajte mapu</div>
    <div><span class="legend-point"></span> Tačka za „Punjači u blizini“</div>`;
  return box;
};
legend.addTo(map);

// ---------- text helpers ----------

// A value, or "N/A" when the data doesn't have it.
const show = (value) => (value === undefined || value === null || value === "" ? NA : String(value));
const yesNo = (value) => (value === true ? "Da" : value === false ? "Ne" : NA);
const formatDate = (iso) => (iso ? new Date(iso).toLocaleString("sr-Latn-RS") : NA);

// "Prikazan 1 punjač", "Prikazana 3 punjača", "Prikazano 28 punjača": Serbian has three plural forms.
const shownText = (n) => {
  const [mod10, mod100] = [n % 10, n % 100];
  if (mod10 === 1 && mod100 !== 11) return `Prikazan ${n} punjač`;
  if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) return `Prikazana ${n} punjača`;
  return `Prikazano ${n} punjača`;
};

// Builds an element. Text always goes in as textContent, never innerHTML: it comes from OCM, and
// whoever writes there could otherwise put a <script> on our page.
const el = (tag, props = {}, ...children) => {
  const node = Object.assign(document.createElement(tag), props);
  node.append(...children.filter((child) => child !== null && child !== undefined));
  return node;
};

const definitionList = (rows) =>
  el("dl", {}, ...rows.flatMap(([label, value]) => [el("dt", { textContent: label }), el("dd", {}, value)]));

// ---------- the API ----------

const api = async (path, options) => {
  const response = await fetch(`${API_URL}${path}`, options);
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw Object.assign(new Error(body.message ?? `HTTP ${response.status}`), { status: response.status });
  return body;
};

const showError = (error) => {
  console.error(error);
  status.textContent = `Greška: ${error.message.replace(/\.$/, "")}. Detalji su u konzoli browsera.`;
  status.classList.add("error");
};

// ---------- the chargers ----------

// "Brzi punjači": 50 kW and more is a fast (DC) charger. 150 -> "150 kW (brzi)"
const FAST_KW = 50;
const formatPower = (kw) =>
  kw == null ? NA : `${kw.toLocaleString("sr-Latn-RS", { maximumFractionDigits: 1 })} kW${kw >= FAST_KW ? " (brzi)" : ""}`;
const formatKinds = (kinds) => (kinds?.length ? kinds.join(", ") : NA);

// The popup for one charger: the basic information from projekat.pdf, "N/A" where something is missing.
const popupFor = (charger) =>
  el(
    "div",
    { className: "popup" },
    el("h3", { textContent: show(charger.title) }),
    definitionList([
      ["Adresa", show(charger.addressLine1)],
      ["Grad", `${show(charger.townName)}, ${show(charger.postcode)}`],
      ["Broj priključaka", show(charger.numberOfPoints)],
      ["Najveća snaga", formatPower(charger.maxPowerKW)],
      ["Priključci", formatKinds(charger.connectorTypes)],
      ["Verifikovan", yesNo(charger.isRecentlyVerified)],
      ["ID", show(charger.chargerId)],
    ]),
    el("button", { type: "button", textContent: "Više detalja", onclick: () => showDetails(charger.chargerId) }),
  );

// The filters of the toolbar as the API's parameters, the same for GET /chargers and GET /nearby.
const addFilters = (params) => {
  if ($("#verified").checked) params.set("verified", "true");
  if ($("#min-points").value !== "1") params.set("minPoints", $("#min-points").value);
  if ($("#min-power").value !== "0") params.set("minPowerKW", $("#min-power").value);
  if ($("#connector").value) params.set("connector", $("#connector").value);
  return params;
};

const filterText = () => {
  const parts = [];
  if ($("#verified").checked) parts.push("samo verifikovani");
  if ($("#min-points").value !== "1") parts.push(`najmanje ${$("#min-points").value} priključka`);
  if ($("#min-power").value !== "0") parts.push(`od ${$("#min-power").value} kW`);
  if ($("#connector").value) parts.push($("#connector").value);
  return parts.length ? ` (${parts.join(", ")})` : "";
};

// Puts these chargers on the map, instead of the ones there. Returns the ones that have coordinates.
const setMarkers = (chargers) => {
  const located = chargers.filter((c) => c.latitude != null && c.longitude != null);
  markers.clearLayers();
  markerById.clear();
  markers.addLayers(
    located.map((charger) => {
      const marker = L.marker([charger.latitude, charger.longitude], {
        icon: ICONS[charger.isRecentlyVerified === true],
        title: charger.title ?? "",
      }).bindPopup(() => popupFor(charger));
      markerById.set(charger.chargerId, marker);
      return marker;
    }),
  );
  return located;
};

const showChargers = (data) => {
  const located = setMarkers(data.chargers);
  if (located.length) map.fitBounds(markers.getBounds(), { padding: [40, 40], maxZoom: 14 });

  status.classList.remove("error");
  status.textContent = `${shownText(located.length)} · ${data.townName}${filterText()}`;
  if (!located.length && data.town) status.textContent += ". Probajte neki grad iz liste.";
  // The list shows the town that was found, whatever way it was written ("БЕОГРАД" -> "Beograd").
  townList.value = [...townList.options].some((o) => o.value === data.townName) ? data.townName : "";
};

// town: as the user wrote it; null for all of Serbia.
const loadChargers = async (town) => {
  const params = new URLSearchParams();
  if (town !== null) params.set("town", town);
  addFilters(params);

  const request = ++lastRequest;
  status.classList.remove("error");
  status.textContent = "Učitavanje…";
  const data = await api(`/chargers?${params}`);
  if (request !== lastRequest) return;
  current = town;
  showChargers(data);
};

// The towns that have chargers, with their counts ("Lista gradova"), and the time of the last sync.
const loadTowns = async () => {
  const data = await api("/towns");
  const towns = [...data.towns].sort((a, b) => a.name.localeCompare(b.name, "sr"));
  const selected = townList.value;
  townList.replaceChildren(
    new Option("Izaberite grad…", ""),
    ...towns.map((t) => new Option(`${t.name} (${t.count})`, t.name)),
  );
  townList.value = selected;
  $("#synced").textContent = data.syncedAt
    ? ` · ${data.chargerCount} punjača, poslednje osvežavanje ${formatDate(data.syncedAt)}`
    : " · podaci još nisu preuzeti";
};

// ---------- "Punjači u blizini" ----------

// The point: a purple dot, which can be dragged somewhere else.
const POINT_ICON = L.divIcon({ className: "point", html: "<span></span>", iconSize: [22, 22], iconAnchor: [11, 11] });

// 0.503 -> "503 m", 12.345 -> "12,3 km"
const formatKm = (km) =>
  km < 1 ? `${Math.round(km * 1000)} m` : `${km.toLocaleString("sr-Latn-RS", { maximumFractionDigits: 1 })} km`;

// The panel is open: a click on the map now puts the point there.
const openNearby = () => {
  nearby.hidden = false;
  map.getContainer().classList.add("picking");
  map.invalidateSize();
  if (!point) nearbySummary.textContent = "Tačka još nije postavljena.";
};

// Back to the town (or all of Serbia) that was on the map before.
const closeNearby = () => {
  const wasOpen = !nearby.hidden;
  nearby.hidden = true;
  map.getContainer().classList.remove("picking");
  pointLayer.clearLayers();
  point = null;
  nearbyList.replaceChildren();
  map.invalidateSize();
  return wasOpen;
};

const drawPoint = () => {
  pointLayer.clearLayers();
  // interactive: false, so a click inside the circle reaches the map and moves the point.
  L.circle(point, { radius: Number(radiusSelect.value) * 1000, color: COLORS.point, weight: 2, fillOpacity: 0.06, interactive: false })
    .addTo(pointLayer);
  L.marker(point, { icon: POINT_ICON, draggable: true, keyboard: false, zIndexOffset: 1000, title: "Vaša tačka (prevucite je)" })
    .on("dragend", (event) => setPoint(event.target.getLatLng()))
    .addTo(pointLayer);
};

// Is the map zooming or moving right now (e.g. just after the circle was drawn)?
let mapMoving = false;
map.on("movestart", () => (mapMoving = true)).on("moveend", () => (mapMoving = false));

// Opens the popup of a charger on the map, zooming in if it is inside a group of markers. While the map
// is still moving, zoomToShowLayer would get lost, so it waits for the move to end.
const openMarker = (id) => {
  const marker = markerById.get(id);
  if (!marker) return;
  const open = () => markers.zoomToShowLayer(marker, () => marker.openPopup());
  if (mapMoving) map.once("moveend", open);
  else open();
};

const nearbyItem = (charger) =>
  el(
    "li",
    {},
    el(
      "button",
      { type: "button", onclick: () => openMarker(charger.chargerId) },
      el("span", { className: "distance", textContent: formatKm(charger.distanceKm) }),
      el("strong", { textContent: show(charger.title) }),
      el("small", { textContent: [charger.addressLine1, charger.townName].filter(Boolean).join(", ") || NA }),
      charger.maxPowerKW == null
        ? null
        : el("small", { className: "power", textContent: `${formatPower(charger.maxPowerKW)} · ${formatKinds(charger.connectorTypes)}` }),
    ),
  );

const showNearby = (data) => {
  // On the map: the chargers in the circle. When there are none, the nearest one, outside the circle.
  const shown = data.count ? data.chargers : data.nearest ? [data.nearest] : [];
  const located = setMarkers(shown);
  const bounds = pointLayer.getLayers()[0].getBounds();
  for (const c of located) bounds.extend([c.latitude, c.longitude]);
  map.fitBounds(bounds, { padding: [30, 30] });

  townList.value = "";
  status.classList.remove("error");
  status.textContent = `${shownText(data.count)} · u krugu od ${data.radiusKm} km${filterText()}`;
  if (data.count) {
    nearbySummary.textContent = `Najbliži je ${formatKm(data.chargers[0].distanceKm)} od tačke. Kliknite na punjač da ga vidite na mapi.`;
  } else if (data.nearest) {
    nearbySummary.textContent = `U krugu od ${data.radiusKm} km nema punjača. Najbliži je ${formatKm(data.nearest.distanceKm)} od tačke:`;
  } else {
    nearbySummary.textContent = "Nema nijednog punjača.";
  }
  nearbyList.replaceChildren(...shown.map(nearbyItem));
};

// The server finds the chargers around the point: GET /nearby, with the same filters as the list.
const loadNearby = async () => {
  const params = new URLSearchParams({ lat: point.lat.toFixed(5), lon: point.lng.toFixed(5), radiusKm: radiusSelect.value });
  addFilters(params);
  drawPoint();

  const request = ++lastRequest;
  status.classList.remove("error");
  status.textContent = "Učitavanje…";
  nearbySummary.textContent = "Tražim punjače…";
  const data = await api(`/nearby?${params}`);
  if (request !== lastRequest) return;
  showNearby(data);
};

const setPoint = (latlng) => {
  point = L.latLng(latlng);
  run(loadNearby());
};

// What the map shows now, loaded again (after a filter changes, or after "Osveži podatke").
const reload = () => (point ? loadNearby() : loadChargers(current));

// ---------- details ("Detalji punjača") ----------

const connectionsTable = (connections) => {
  if (!connections?.length) return el("p", { textContent: "Nema podataka o priključcima." });
  const header = el("tr", {}, ...["Tip", "Snaga", "Struja", "Kom.", "Status"].map((h) => el("th", { textContent: h })));
  const rows = connections.map((c) =>
    el(
      "tr",
      {},
      el("td", { textContent: show(c.type) }),
      el("td", { textContent: c.powerKW != null ? `${c.powerKW} kW` : NA }),
      el("td", { textContent: show(c.currentType) }),
      el("td", { textContent: show(c.quantity) }),
      el("td", { textContent: show(c.status) }),
    ),
  );
  return el("table", {}, el("thead", {}, header), el("tbody", {}, ...rows));
};

const link = (href, text) => el("a", { href, textContent: text, target: "_blank", rel: "noopener" });

const renderDetails = (c) => {
  const d = c.details ?? {};
  const operator = d.operatorWebsite ? link(d.operatorWebsite, show(d.operator)) : show(d.operator);
  const address = [c.addressLine1, d.addressLine2].filter(Boolean).join(", ");
  const comments = [d.generalComments, d.accessComments].filter(Boolean).join(" ");

  detailsBody.replaceChildren(
    el("h2", { textContent: show(c.title) }),
    definitionList([
      ["Adresa", show(address)],
      ["Grad", `${show(c.townName)}, ${show(c.postcode)}`],
      ["Grad u OCM podacima", show(c.townRaw)],
      ["Koordinate", c.latitude != null ? `${c.latitude.toFixed(5)}, ${c.longitude.toFixed(5)}` : NA],
      ["Operater", operator],
      ["Način korišćenja", show(d.usageType)],
      ["Cena", show(d.usageCost)],
      ["Status", show(d.status)],
      ["Broj priključaka", show(c.numberOfPoints)],
      ["Najveća snaga", formatPower(c.maxPowerKW)],
      ["Vrste priključaka", formatKinds(c.connectorTypes)],
      ["Verifikovan", `${yesNo(c.isRecentlyVerified)} (poslednja provera: ${formatDate(d.dateLastVerified)})`],
      ["Napomene", show(comments)],
      ["ID", show(c.chargerId)],
    ]),
    el("h3", { textContent: "Priključci" }),
    connectionsTable(d.connections),
    el(
      "p",
      { className: "links" },
      link(`https://openchargemap.org/site/poi/details/${encodeURIComponent(c.chargerId)}`, "Open Charge Map"),
      " · ",
      link(`https://www.openstreetmap.org/?mlat=${c.latitude}&mlon=${c.longitude}#map=17/${c.latitude}/${c.longitude}`, "OpenStreetMap"),
    ),
  );
};

// The page asks the server for one charger by its ID: GET /chargers/{id}.
const showDetails = async (id) => {
  details.hidden = false;
  map.invalidateSize();
  detailsBody.replaceChildren(el("p", { textContent: "Učitavanje…" }));
  try {
    renderDetails(await api(`/chargers/${encodeURIComponent(id)}`));
  } catch (error) {
    detailsBody.replaceChildren(el("p", { className: "error", textContent: `Greška: ${error.message}` }));
  }
};

$("#details-close").addEventListener("click", () => {
  details.hidden = true;
  map.invalidateSize();
});

// ---------- the controls ----------

const run = (promise) =>
  promise.catch((error) => {
    showError(error);
    if (point) nearbySummary.textContent = "";
  });

$("#search").addEventListener("submit", (event) => {
  event.preventDefault();
  if (!townInput.value.trim()) {
    status.textContent = "Upišite naziv grada, ili izaberite „Cela Srbija“.";
    return;
  }
  closeNearby();
  run(loadChargers(townInput.value));
});

townList.addEventListener("change", () => {
  if (!townList.value) return;
  townInput.value = townList.value;
  closeNearby();
  run(loadChargers(townList.value));
});

$("#all").addEventListener("click", () => {
  townList.value = "";
  closeNearby();
  run(loadChargers(null));
});

for (const filter of ["#verified", "#min-points", "#min-power", "#connector"]) {
  $(filter).addEventListener("change", () => run(reload()));
}

// "Punjači u blizini"
$("#nearby-open").addEventListener("click", openNearby);
$("#nearby-close").addEventListener("click", () => {
  if (closeNearby()) run(loadChargers(current));
});
map.on("click", (event) => {
  if (!nearby.hidden) setPoint(event.latlng);
});
radiusSelect.addEventListener("change", () => {
  if (point) run(loadNearby());
});
$("#my-location").addEventListener("click", () => {
  if (!navigator.geolocation) {
    nearbySummary.textContent = "Browser ne daje lokaciju. Kliknite na mapu.";
    return;
  }
  nearbySummary.textContent = "Tražim vašu lokaciju…";
  navigator.geolocation.getCurrentPosition(
    (position) => setPoint([position.coords.latitude, position.coords.longitude]),
    (error) => {
      nearbySummary.textContent = `Lokacija nije dostupna (${error.message}). Kliknite na mapu.`;
    },
    { timeout: 10000 },
  );
});

// "Ručno osvežavanje": the server downloads the newest data from OCM right now (POST /sync).
$("#refresh").addEventListener("click", async (event) => {
  const button = event.currentTarget;
  button.disabled = true;
  status.classList.remove("error");
  status.textContent = "Preuzimanje najnovijih podataka sa Open Charge Map…";
  try {
    const result = await api("/sync", { method: "POST" });
    await Promise.all([loadTowns(), reload()]);
    status.textContent += ` · podaci osveženi (${result.written} punjača sa OCM-a)`;
  } catch (error) {
    // 429: the data was synced less than a minute ago (by the schedule or a click). Not an error.
    if (error.status === 429) status.textContent = error.message;
    else showError(error);
  } finally {
    button.disabled = false;
  }
});

// ---------- start ----------

if (!API_URL) {
  status.textContent = "Adresa API-ja nije poznata: pokrenite npm run upload, ili dodajte ?api=<URL iz npm run url> na kraj adrese.";
  status.classList.add("error");
} else {
  // The town list first, so the search can select its town in it. Without the list the map still works.
  loadTowns()
    .catch((error) => console.error(error))
    .finally(() => run(loadChargers(current)));
}
