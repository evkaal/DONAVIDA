package handlers

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Geocodificación automática de instituciones con Nominatim
// (OpenStreetMap, gratis, sin llave ni tarjeta).
//
// Cuando se registra una institución nueva, el backend busca las
// coordenadas de su dirección y las guarda en latitud/longitud, para que
// nazca ya con pin, distancia y ruta en el mapa de la app. El mapa en sí
// sigue siendo Mapbox: Nominatim solo convierte la dirección en números,
// por detrás, sin cambiar nada de lo que se ve.
//
// Es best-effort y nunca rompe el registro: si no hay red, Nominatim no
// responde o la dirección es vaga, la institución queda sin coordenadas
// (como antes) y se pueden poner después con un UPDATE. Nominatim pide
// máximo 1 petición por segundo y un User-Agent que identifique la app;
// registrar una institución es una acción rara de un administrador, así
// que no hay riesgo de saturarlo.

const geocodeUserAgent = "DONAVIDA/1.0 (https://donavida.casa)"
const geocodeTimeout = 5 * time.Second

// Oaxaca de Juárez y alrededores: si Nominatim devuelve un punto fuera
// de este cuadro, es otra ciudad con una calle del mismo nombre y se
// descarta (mejor sin coordenadas que con unas de otra ciudad).
const (
	geocodeLatMin = 16.95
	geocodeLatMax = 17.15
	geocodeLonMin = -96.85
	geocodeLonMax = -96.60
)

// geocodificarDireccion pregunta a Nominatim por una dirección y devuelve
// latitud y longitud. ok=false si no hay resultados, no hay red o el
// punto cae fuera de Oaxaca.
func geocodificarDireccion(consulta string) (lat, lon float64, ok bool) {
	consulta = strings.TrimSpace(consulta)
	if consulta == "" {
		return 0, 0, false
	}
	endpoint := "https://nominatim.openstreetmap.org/search?" + url.Values{
		"q":      {consulta},
		"format": {"json"},
		"limit":  {"1"},
	}.Encode()
	cliente := &http.Client{Timeout: geocodeTimeout}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, 0, false
	}
	req.Header.Set("User-Agent", geocodeUserAgent)
	resp, err := cliente.Do(req)
	if err != nil {
		log.Printf("Geocodificación: sin respuesta de Nominatim (%v)", err)
		return 0, 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("Geocodificación: Nominatim devolvió %s", resp.Status)
		return 0, 0, false
	}
	var resultados []struct {
		Lat string `json:"lat"`
		Lon string `json:"lon"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&resultados); err != nil {
		log.Printf("Geocodificación: respuesta ilegible (%v)", err)
		return 0, 0, false
	}
	if len(resultados) == 0 {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(resultados[0].Lat, 64)
	lon, err2 := strconv.ParseFloat(resultados[0].Lon, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if lat < geocodeLatMin || lat > geocodeLatMax || lon < geocodeLonMin || lon > geocodeLonMax {
		log.Printf("Geocodificación: punto fuera de Oaxaca (%f, %f) para %q, se descarta", lat, lon, consulta)
		return 0, 0, false
	}
	return lat, lon, true
}

// geocodificarInstitucion arma la consulta con los datos del registro:
// primero la dirección completa (calle + colonia + CP), luego el nombre
// de la institución + colonia (Nominatim conoce muchos bancos y
// hospitales como puntos de interés) y, como último recurso, solo la
// colonia (el pin queda en la colonia correcta, aunque no en el edificio
// exacto; mejor eso que sin pin).
func geocodificarInstitucion(nombre, calleNumero, colonia, cp string) (float64, float64, bool) {
	partes := []string{}
	if strings.TrimSpace(calleNumero) != "" {
		partes = append(partes, strings.TrimSpace(calleNumero))
	}
	if strings.TrimSpace(colonia) != "" {
		partes = append(partes, strings.TrimSpace(colonia))
	}
	partes = append(partes, "Oaxaca de Juárez", "Oaxaca")
	if strings.TrimSpace(cp) != "" {
		partes = append(partes, strings.TrimSpace(cp))
	}
	partes = append(partes, "México")
	consultas := []string{strings.Join(partes, ", ")}
	if strings.TrimSpace(nombre) != "" {
		partesNombre := []string{strings.TrimSpace(nombre)}
		if strings.TrimSpace(colonia) != "" {
			partesNombre = append(partesNombre, strings.TrimSpace(colonia))
		}
		partesNombre = append(partesNombre, "Oaxaca de Juárez", "Oaxaca", "México")
		consultas = append(consultas, strings.Join(partesNombre, ", "))
	}
	if strings.TrimSpace(colonia) != "" {
		consultas = append(consultas, strings.TrimSpace(colonia)+", Oaxaca de Juárez, Oaxaca, México")
	}
	for _, q := range consultas {
		if lat, lon, ok := geocodificarDireccion(q); ok {
			return lat, lon, true
		}
	}
	return 0, 0, false
}
