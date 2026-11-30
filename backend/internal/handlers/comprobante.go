package handlers

import (
	"database/sql"
	"donavida-backend/internal/database"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Comprobante de donación (migración 000008: columna `comprobante_path`
// en `donaciones`).
//
//   - POST /api/donaciones/{id}/comprobante: el donante dueño (o el
//     admin general) sube la imagen del comprobante. Máx 5 MB, solo
//     JPEG/PNG/WebP. Se guarda en UPLOADS_DIR (por defecto
//     ./uploads/comprobantes) como donacion_<id>_<timestamp>.<ext>.
//   - GET /api/donaciones/{id}/comprobante: sirve el archivo (el donante
//     dueño, el admin general o el admin de institución).
//
// La ruta guardada en `comprobante_path` es relativa al directorio de
// trabajo del backend (por ejemplo
// "uploads/comprobantes/donacion_12_1700000000.jpg").
// ---------------------------------------------------------------------------

const maxComprobanteBytes = 5 << 20 // 5 MB

// uploadsDirComprobante devuelve el directorio de comprobantes (env
// UPLOADS_DIR o el valor por defecto) y lo crea si no existe.
func uploadsDirComprobante() (string, error) {
	dir := strings.TrimSpace(os.Getenv("UPLOADS_DIR"))
	if dir == "" {
		dir = "./uploads/comprobantes"
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

// donacionDeSesion resuelve la donación por id y dice si la sesión puede
// verla: el donante móvil dueño, o (permitirAdmin) el admin general (y,
// solo para lectura, el admin de institución).
func donacionDeSesion(r *http.Request, donacionID int, permitirAdmin bool, permitirAdminInst bool) (bool, int) {
	sesion, ok := sesionDesdeToken(r)
	if !ok {
		return false, http.StatusUnauthorized
	}
	var duenoID int
	var instID int
	err := database.DB.QueryRow(
		`SELECT usuario_movil_id, institucion_id FROM donaciones WHERE id = $1`, donacionID).Scan(&duenoID, &instID)
	if err != nil {
		return false, http.StatusNotFound
	}
	if sesion.EsMovil {
		if duenoID == sesion.ID {
			return true, 0
		}
		return false, http.StatusForbidden
	}
	if !permitirAdmin {
		return false, http.StatusForbidden
	}
	if sesion.RolID == 1 {
		return true, 0
	}
	if permitirAdminInst && sesion.RolID == 2 {
		return true, 0
	}
	return false, http.StatusForbidden
}

// SubirComprobante atiende POST /api/donaciones/{id}/comprobante.
func SubirComprobante(w http.ResponseWriter, r *http.Request, donacionID int) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	// Solo el donante dueño o el admin general pueden subir el comprobante.
	if ok, status := donacionDeSesion(r, donacionID, true, false); !ok {
		if status == http.StatusUnauthorized {
			http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		} else if status == http.StatusNotFound {
			http.Error(w, "Donación no encontrada", http.StatusNotFound)
		} else {
			http.Error(w, "No puedes subir el comprobante de esta donación", http.StatusForbidden)
		}
		return
	}
	// Límite duro del cuerpo (5 MB del archivo + sobrecarga del multipart).
	r.Body = http.MaxBytesReader(w, r.Body, maxComprobanteBytes+1024*1024)
	if err := r.ParseMultipartForm(maxComprobanteBytes); err != nil {
		http.Error(w, "El comprobante es demasiado grande (máximo 5 MB)", http.StatusBadRequest)
		return
	}
	f, fh, err := r.FormFile("comprobante")
	if err != nil {
		http.Error(w, "Se requiere el archivo 'comprobante'", http.StatusBadRequest)
		return
	}
	defer f.Close()
	if fh.Size > maxComprobanteBytes {
		http.Error(w, "El comprobante es demasiado grande (máximo 5 MB)", http.StatusBadRequest)
		return
	}
	// Se lee el archivo completo (máx 5 MB) y se valida el tipo real por
	// su contenido, no solo por lo que dice el cliente.
	data, err := io.ReadAll(io.LimitReader(f, maxComprobanteBytes+1))
	if err != nil {
		http.Error(w, "Error al leer el comprobante", http.StatusBadRequest)
		return
	}
	if int64(len(data)) > maxComprobanteBytes {
		http.Error(w, "El comprobante es demasiado grande (máximo 5 MB)", http.StatusBadRequest)
		return
	}
	tipoContenido := http.DetectContentType(data)
	var ext string
	switch tipoContenido {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	default:
		http.Error(w, "El comprobante debe ser una imagen JPEG, PNG o WebP", http.StatusBadRequest)
		return
	}
	dir, err := uploadsDirComprobante()
	if err != nil {
		http.Error(w, "Error al preparar el almacenamiento de comprobantes", http.StatusInternalServerError)
		return
	}
	nombre := "donacion_" + strconv.Itoa(donacionID) + "_" + strconv.FormatInt(time.Now().Unix(), 10) + ext
	ruta := filepath.Join(dir, nombre)
	if err := os.WriteFile(ruta, data, 0644); err != nil {
		http.Error(w, "Error al guardar el comprobante", http.StatusInternalServerError)
		return
	}
	if _, err := database.DB.Exec(
		`UPDATE donaciones SET comprobante_path = $1 WHERE id = $2`, ruta, donacionID); err != nil {
		_ = os.Remove(ruta)
		http.Error(w, "Error al registrar el comprobante", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"mensaje":         "Comprobante subido",
		"comprobante_url": "/api/donaciones/" + strconv.Itoa(donacionID) + "/comprobante",
	})
}

// ServirComprobante atiende GET /api/donaciones/{id}/comprobante.
func ServirComprobante(w http.ResponseWriter, r *http.Request, donacionID int) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if ok, status := donacionDeSesion(r, donacionID, true, true); !ok {
		if status == http.StatusUnauthorized {
			http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		} else if status == http.StatusNotFound {
			http.Error(w, "Donación no encontrada", http.StatusNotFound)
		} else {
			http.Error(w, "No puedes ver el comprobante de esta donación", http.StatusForbidden)
		}
		return
	}
	var ruta sql.NullString
	if err := database.DB.QueryRow(
		`SELECT comprobante_path FROM donaciones WHERE id = $1`, donacionID).Scan(&ruta); err != nil {
		http.Error(w, "Donación no encontrada", http.StatusNotFound)
		return
	}
	if !ruta.Valid || strings.TrimSpace(ruta.String) == "" {
		http.Error(w, "Esta donación no tiene comprobante", http.StatusNotFound)
		return
	}
	if _, err := os.Stat(ruta.String); err != nil {
		http.Error(w, "El archivo del comprobante no existe", http.StatusNotFound)
		return
	}
	http.ServeFile(w, r, ruta.String)
}

// ComprobanteDonacion atiende todo lo que cuelga de
// /api/donaciones/{id}/comprobante (POST sube, GET sirve).
func ComprobanteDonacion(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/donaciones/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 2 || parts[1] != "comprobante" {
		http.Error(w, "Ruta inválida", http.StatusNotFound)
		return
	}
	id, err := strconv.Atoi(parts[0])
	if err != nil {
		http.Error(w, "Ruta inválida: se espera /api/donaciones/{id}/comprobante", http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodPost:
		SubirComprobante(w, r, id)
	case http.MethodGet:
		ServirComprobante(w, r, id)
	default:
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
	}
}
