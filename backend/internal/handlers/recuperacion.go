package handlers

import (
	"crypto/rand"
	"database/sql"
	"donavida-backend/internal/database"
	"donavida-backend/internal/email"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// ---------------------------------------------------------------------------
// Recuperación de contraseña (web y móvil).
//
// Flujo en dos pasos:
//   1) POST /api/auth/recuperar {correo}: genera un código de 6 dígitos,
//      guarda SOLO su hash bcrypt (el código en claro nunca se guarda),
//      expira en 1 hora y lo envía por correo con Resend.
//   2) POST /api/auth/restablecer {correo, codigo, nueva_password}:
//      valida el código y cambia la contraseña (bcrypt) en la tabla que
//      corresponda (`usuarios_moviles` o `usuarios`, según el `tipo`
//      guardado al pedir el código).
//
// Seguridad: si el correo no existe se responde el mismo mensaje genérico
// de éxito (no se revela si la cuenta existe). Los códigos previos de ese
// correo se marcan como usados al pedir uno nuevo, así que solo el último
// código vale. Un código solo se puede usar una vez.
// ---------------------------------------------------------------------------

// generarCodigoRecuperacion devuelve un código de 6 dígitos (100000-999999).
func generarCodigoRecuperacion() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()+100000), nil
}

// buscarCuentaPorCorreo busca el correo primero en `usuarios_moviles`
// (tipo 'movil') y si no, en `usuarios` (tipo 'web'). Devuelve el tipo o
// "" si no existe en ninguna tabla.
func buscarCuentaPorCorreo(correo string) string {
	var n int
	if err := database.DB.QueryRow(
		`SELECT COUNT(*) FROM usuarios_moviles WHERE correo = $1`, correo).Scan(&n); err == nil && n > 0 {
		return "movil"
	}
	if err := database.DB.QueryRow(
		`SELECT COUNT(*) FROM usuarios WHERE email = $1`, correo).Scan(&n); err == nil && n > 0 {
		return "web"
	}
	return ""
}

// POST /api/auth/recuperar — pide el código de recuperación por correo.
func SolicitarRecuperacion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Correo string `json:"correo"`
		Email  string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos: "+err.Error(), http.StatusBadRequest)
		return
	}
	correo := strings.TrimSpace(input.Correo)
	if correo == "" {
		correo = strings.TrimSpace(input.Email)
	}
	if correo == "" || !strings.Contains(correo, "@") {
		http.Error(w, "Se requiere un correo electrónico válido", http.StatusBadRequest)
		return
	}

	// Mensaje genérico: se responde igual exista o no la cuenta, para no
	// revelar si el correo está registrado.
	mensajeGenerico := "Si el correo está registrado, recibirás un código de recuperación. Revisa tu bandeja de entrada (y el spam)."
	tipo := buscarCuentaPorCorreo(correo)
	if tipo == "" {
		writeJSON(w, http.StatusOK, map[string]string{"mensaje": mensajeGenerico})
		return
	}

	codigo, err := generarCodigoRecuperacion()
	if err != nil {
		log.Printf("Recuperación: no se pudo generar el código para %s: %v", correo, err)
		http.Error(w, "Error al generar el código de recuperación", http.StatusInternalServerError)
		return
	}
	codigoHash, err := bcrypt.GenerateFromPassword([]byte(codigo), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("Recuperación: no se pudo hashear el código para %s: %v", correo, err)
		http.Error(w, "Error al generar el código de recuperación", http.StatusInternalServerError)
		return
	}
	// Los códigos previos de este correo ya no valen: solo el último.
	if _, err := database.DB.Exec(
		`UPDATE recuperacion_password SET usado = true WHERE email = $1 AND usado = false`, correo); err != nil {
		log.Printf("Recuperación: no se pudieron invalidar códigos previos de %s: %v", correo, err)
	}
	if _, err := database.DB.Exec(
		`INSERT INTO recuperacion_password (email, codigo_hash, tipo, expira_at) VALUES ($1, $2, $3, $4)`,
		correo, string(codigoHash), tipo, time.Now().Add(time.Hour)); err != nil {
		log.Printf("Recuperación: no se pudo guardar el código para %s: %v", correo, err)
		http.Error(w, "Error al generar el código de recuperación", http.StatusInternalServerError)
		return
	}

	// El código se envía por correo (best-effort: si Resend falla, el
	// usuario puede pedir otro código; no se revela el fallo al cliente
	// para no dar pistas, solo se registra en el log).
	htmlBody := fmt.Sprintf(`<div style="font-family: sans-serif; max-width: 480px; margin: 0 auto;">
		<h2 style="color: #991b1b;">Recupera tu contraseña DONAVIDA</h2>
		<p>Recibimos una solicitud para restablecer la contraseña de tu cuenta. Usa este código:</p>
		<p style="font-size: 32px; font-weight: 800; letter-spacing: 6px; text-align: center; color: #1e293b; background: #f8fafc; border-radius: 12px; padding: 16px;">%s</p>
		<p>El código expira en <strong>1 hora</strong> y solo se puede usar una vez.</p>
		<p style="color: #64748b; font-size: 14px;">Si no pediste restablecer tu contraseña, ignora este correo: tu contraseña no ha cambiado.</p>
	</div>`, codigo)
	textBody := fmt.Sprintf("Recupera tu contraseña DONAVIDA\n\nTu código es: %s\n\nEl código expira en 1 hora y solo se puede usar una vez.\nSi no pediste restablecer tu contraseña, ignora este correo: tu contraseña no ha cambiado.", codigo)
	if err := email.Send(correo, "Recupera tu contraseña DONAVIDA", htmlBody, textBody); err != nil {
		log.Printf("Recuperación: no se pudo enviar el código a %s: %v", correo, err)
	}

	writeJSON(w, http.StatusOK, map[string]string{"mensaje": mensajeGenerico})
}

// POST /api/auth/restablecer — valida el código y cambia la contraseña.
func RestablecerPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Correo        string `json:"correo"`
		Email         string `json:"email"`
		Codigo        string `json:"codigo"`
		NuevaPassword string `json:"nueva_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos: "+err.Error(), http.StatusBadRequest)
		return
	}
	correo := strings.TrimSpace(input.Correo)
	if correo == "" {
		correo = strings.TrimSpace(input.Email)
	}
	codigo := strings.TrimSpace(input.Codigo)
	if correo == "" || codigo == "" {
		http.Error(w, "Se requieren el correo y el código de recuperación", http.StatusBadRequest)
		return
	}
	if !contrasenaSegura(input.NuevaPassword) {
		http.Error(w, "La contraseña debe tener al menos 8 caracteres e incluir mayúsculas, minúsculas y números.", http.StatusBadRequest)
		return
	}

	// Código vigente: el más reciente no usado y no expirado para ese correo.
	var codigoID int
	var codigoHash, tipo string
	err := database.DB.QueryRow(`
		SELECT id, codigo_hash, tipo FROM recuperacion_password
		WHERE email = $1 AND usado = false AND expira_at > now()
		ORDER BY created_at DESC LIMIT 1`, correo).Scan(&codigoID, &codigoHash, &tipo)
	if err != nil {
		http.Error(w, "El código no es válido o ya expiró. Pide uno nuevo.", http.StatusBadRequest)
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(codigoHash), []byte(codigo)); err != nil {
		http.Error(w, "El código no es válido o ya expiró. Pide uno nuevo.", http.StatusBadRequest)
		return
	}

	nuevoHash, err := bcrypt.GenerateFromPassword([]byte(input.NuevaPassword), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "Error al actualizar la contraseña", http.StatusInternalServerError)
		return
	}
	// La contraseña se cambia en la tabla que corresponde al tipo guardado
	// (el `tipo` viene del CHECK de la tabla, solo 'movil' o 'web').
	var res sql.Result
	if tipo == "movil" {
		res, err = database.DB.Exec(
			`UPDATE usuarios_moviles SET password_hash = $1 WHERE correo = $2`,
			string(nuevoHash), correo)
	} else {
		res, err = database.DB.Exec(
			`UPDATE usuarios SET password_hash = $1 WHERE email = $2`,
			string(nuevoHash), correo)
	}
	if err != nil {
		log.Printf("Recuperación: no se pudo actualizar la contraseña de %s (%s): %v", correo, tipo, err)
		http.Error(w, "Error al actualizar la contraseña", http.StatusInternalServerError)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		http.Error(w, "La cuenta ya no existe", http.StatusNotFound)
		return
	}
	// El código ya se usó: no vale de nuevo.
	if _, err := database.DB.Exec(
		`UPDATE recuperacion_password SET usado = true WHERE id = $1`, codigoID); err != nil {
		log.Printf("Recuperación: no se pudo marcar como usado el código %d: %v", codigoID, err)
	}
	writeJSON(w, http.StatusOK, map[string]string{"mensaje": "Contraseña actualizada. Ya puedes iniciar sesión con tu nueva contraseña."})
}
