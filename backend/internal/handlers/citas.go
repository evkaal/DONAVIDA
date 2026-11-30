package handlers

import (
	"database/sql"
	"donavida-backend/internal/database"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Citas para agendar una donación (tabla `citas`, migración 000008).
//
//   - El donante móvil crea su cita (POST /api/citas), ve las suyas
//     (GET /api/citas) y cancela la suya (DELETE /api/citas/{id}).
//   - La institución confirma o cancela la cita (PATCH /api/citas/{id},
//     rol 1 admin general o rol 2 admin de institución) y ve las citas
//     de su institución (GET /api/citas/institucion; rol 1 ve todas).
//
// La cita nace en estado 'pendiente'. El donante solo puede cancelar
// la suya si está 'pendiente' o 'confirmada'.
// ---------------------------------------------------------------------------

// parseFechaHoraCita acepta ISO 8601 con zona (lo que envía Flutter con
// DateTime.toIso8601String()) y, por tolerancia, fecha-hora sin zona
// (se interpreta en la hora local del servidor).
func parseFechaHoraCita(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("fecha_hora no válida: usa ISO 8601, por ejemplo 2026-12-05T10:30:00-06:00")
}

// POST /api/citas — el donante móvil agenda una donación.
func CrearCita(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionMovilExige(w, r)
	if !ok {
		return
	}
	var input struct {
		InstitucionID int    `json:"institucion_id"`
		FechaHora     string `json:"fecha_hora"`
		Notas         string `json:"notas"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos: "+err.Error(), http.StatusBadRequest)
		return
	}
	if input.InstitucionID <= 0 {
		http.Error(w, "La institución es obligatoria", http.StatusBadRequest)
		return
	}
	var nombreInst string
	err := database.DB.QueryRow(
		`SELECT nombre FROM instituciones WHERE id = $1 AND activo = true`, input.InstitucionID).Scan(&nombreInst)
	if err != nil {
		http.Error(w, "Institución no encontrada", http.StatusBadRequest)
		return
	}
	fechaHora, err := parseFechaHoraCita(input.FechaHora)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !fechaHora.After(time.Now()) {
		http.Error(w, "La fecha y hora de la cita debe ser futura", http.StatusBadRequest)
		return
	}
	var notas interface{}
	if strings.TrimSpace(input.Notas) != "" {
		notas = strings.TrimSpace(input.Notas)
	}
	var nuevoID int
	err = database.DB.QueryRow(
		`INSERT INTO citas (usuario_movil_id, institucion_id, fecha_hora, estado, notas)
		 VALUES ($1, $2, $3, 'pendiente', $4) RETURNING id`,
		sesion.ID, input.InstitucionID, fechaHora, notas).Scan(&nuevoID)
	if err != nil {
		http.Error(w, "Error al agendar la cita", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"mensaje": "Cita agendada. La institución la confirmará.",
		"id":      nuevoID,
		"estado":  "pendiente",
	})
}

// GET /api/citas — las citas del donante móvil, de la más reciente a la más antigua.
func ListarMisCitas(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionMovilExige(w, r)
	if !ok {
		return
	}
	type cita struct {
		ID          int     `json:"id"`
		Institucion string  `json:"institucion"`
		FechaHora   string  `json:"fecha_hora"`
		Estado      string  `json:"estado"`
		Notas       *string `json:"notas"`
	}
	rows, err := database.DB.Query(`
		SELECT c.id, i.nombre, c.fecha_hora, c.estado, c.notas
		FROM citas c JOIN instituciones i ON i.id = c.institucion_id
		WHERE c.usuario_movil_id = $1
		ORDER BY c.fecha_hora DESC, c.id DESC`, sesion.ID)
	if err != nil {
		http.Error(w, "Error al obtener las citas", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	lista := []cita{}
	for rows.Next() {
		var c cita
		var fh time.Time
		if err := rows.Scan(&c.ID, &c.Institucion, &fh, &c.Estado, &c.Notas); err != nil {
			continue
		}
		c.FechaHora = fh.Format(time.RFC3339)
		lista = append(lista, c)
	}
	writeJSON(w, http.StatusOK, lista)
}

// DELETE /api/citas/{id} — el donante cancela SU cita (solo si está
// 'pendiente' o 'confirmada').
func CancelarCita(w http.ResponseWriter, r *http.Request, id int) {
	if r.Method != http.MethodDelete {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionMovilExige(w, r)
	if !ok {
		return
	}
	res, err := database.DB.Exec(
		`UPDATE citas SET estado = 'cancelada'
		 WHERE id = $1 AND usuario_movil_id = $2 AND estado IN ('pendiente', 'confirmada')`,
		id, sesion.ID)
	if err != nil {
		http.Error(w, "Error al cancelar la cita", http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "Cita no encontrada o ya no se puede cancelar", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"mensaje": "Cita cancelada"})
}

// PATCH /api/citas/{id} — la institución confirma o cancela la cita
// (rol 1 admin general: cualquiera; rol 2 admin de institución: solo
// las de su institución).
func ActualizarCita(w http.ResponseWriter, r *http.Request, id int) {
	if r.Method != http.MethodPatch {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	if sesion.EsMovil || (sesion.RolID != 1 && sesion.RolID != 2) {
		http.Error(w, "Solo el administrador general o el administrador de la institución pueden actualizar citas", http.StatusForbidden)
		return
	}
	var input struct {
		Estado string `json:"estado"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos: "+err.Error(), http.StatusBadRequest)
		return
	}
	estado := strings.ToLower(strings.TrimSpace(input.Estado))
	if estado != "confirmada" && estado != "cancelada" {
		http.Error(w, "Estado no válido: usa 'confirmada' o 'cancelada'", http.StatusBadRequest)
		return
	}
	// La cita debe existir y, si es rol 2, ser de su institución.
	var instCita int
	var estadoActual string
	err := database.DB.QueryRow(
		`SELECT institucion_id, estado FROM citas WHERE id = $1`, id).Scan(&instCita, &estadoActual)
	if err != nil {
		http.Error(w, "Cita no encontrada", http.StatusNotFound)
		return
	}
	if sesion.RolID == 2 {
		if sesion.InstitucionID == nil || instCita != *sesion.InstitucionID {
			http.Error(w, "No puedes actualizar una cita de otra institución", http.StatusForbidden)
			return
		}
	}
	if _, err := database.DB.Exec(
		`UPDATE citas SET estado = $1 WHERE id = $2`, estado, id); err != nil {
		http.Error(w, "Error al actualizar la cita", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"mensaje": "Cita actualizada", "estado": estado})
}

// GET /api/citas/institucion — las citas de la institución (rol 1 ve
// todas, rol 2 solo las suyas), con el nombre y el tipo de sangre del
// donante.
func ListarCitasInstitucion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	if sesion.EsMovil || (sesion.RolID != 1 && sesion.RolID != 2) {
		http.Error(w, "Solo el administrador general o el administrador de la institución pueden ver las citas", http.StatusForbidden)
		return
	}
	type cita struct {
		ID          int     `json:"id"`
		Donante     string  `json:"donante"`
		TipoSangre  string  `json:"tipo_sangre"`
		Institucion string  `json:"institucion"`
		FechaHora   string  `json:"fecha_hora"`
		Estado      string  `json:"estado"`
		Notas       *string `json:"notas"`
	}
	var rows *sql.Rows
	var err error
	if sesion.RolID == 1 {
		rows, err = database.DB.Query(`
			SELECT c.id, um.nombre, um.tipo_sangre, i.nombre, c.fecha_hora, c.estado, c.notas
			FROM citas c
			JOIN usuarios_moviles um ON um.id = c.usuario_movil_id
			JOIN instituciones i ON i.id = c.institucion_id
			ORDER BY c.fecha_hora DESC, c.id DESC`)
	} else {
		rows, err = database.DB.Query(`
			SELECT c.id, um.nombre, um.tipo_sangre, i.nombre, c.fecha_hora, c.estado, c.notas
			FROM citas c
			JOIN usuarios_moviles um ON um.id = c.usuario_movil_id
			JOIN instituciones i ON i.id = c.institucion_id
			WHERE c.institucion_id = $1
			ORDER BY c.fecha_hora DESC, c.id DESC`, *sesion.InstitucionID)
	}
	if err != nil {
		http.Error(w, "Error al obtener las citas", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	lista := []cita{}
	for rows.Next() {
		var c cita
		var fh time.Time
		if err := rows.Scan(&c.ID, &c.Donante, &c.TipoSangre, &c.Institucion, &fh, &c.Estado, &c.Notas); err != nil {
			continue
		}
		c.FechaHora = fh.Format(time.RFC3339)
		lista = append(lista, c)
	}
	writeJSON(w, http.StatusOK, lista)
}

// CitasSubruta atiende todo lo que cuelga de /api/citas/: la lista por
// institución (GET /api/citas/institucion) y las acciones sobre una cita
// (DELETE y PATCH /api/citas/{id}).
func CitasSubruta(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/citas/")
	rest = strings.Trim(rest, "/")
	if rest == "" {
		http.Error(w, "Ruta inválida", http.StatusNotFound)
		return
	}
	if rest == "institucion" {
		ListarCitasInstitucion(w, r)
		return
	}
	if strings.Contains(rest, "/") {
		http.Error(w, "Ruta inválida", http.StatusNotFound)
		return
	}
	id, err := strconv.Atoi(rest)
	if err != nil {
		http.Error(w, "Ruta inválida: se espera /api/citas/{id}", http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodDelete:
		CancelarCita(w, r, id)
	case http.MethodPatch:
		ActualizarCita(w, r, id)
	default:
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
	}
}
