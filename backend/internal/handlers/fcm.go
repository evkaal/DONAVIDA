package handlers

import (
	"bytes"
	"donavida-backend/internal/database"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Notificaciones push con Firebase Cloud Messaging (API legacy, con
// server key).
//
//   - POST /api/donantes/fcm-token: el donante guarda/actualiza el token
//     FCM de su dispositivo (tabla `usuarios_moviles`, migración 000008).
//   - enviarPushFCM: envía un push a un token. Best-effort: si
//     FCM_SERVER_KEY no está configurada no hace nada (solo lo registra
//     en el log) y si FCM falla solo se registra el error; nunca rompe
//     al llamador.
//   - Hook: crearAvisoStockBajoMovil (donantes_stock.go) llama a
//     enviarPushFCM en goroutine después de crear la notificación en BD,
//     para que el aviso de stock bajo le llegue al donante aunque tenga
//     la app cerrada.
//
// Configuración (variables de entorno, ver backend/.env.example):
//
//	FCM_SERVER_KEY — server key de Firebase (consola de Firebase >
//	  Configuración del proyecto > Cloud Messaging). Sin ella no se
//	  envía ningún push. La clave NUNCA se escribe en el código.
// ---------------------------------------------------------------------------

const fcmAPIURL = "https://fcm.googleapis.com/fcm/send"

// enviarPushFCM envía una notificación push a un dispositivo por su
// token FCM. Best-effort: nunca devuelve un error que rompa al llamador.
func enviarPushFCM(fcmToken, titulo, mensaje string) {
	key := strings.TrimSpace(os.Getenv("FCM_SERVER_KEY"))
	if key == "" {
		log.Printf("FCM: FCM_SERVER_KEY no configurada, no se envió el push (título: %q)", titulo)
		return
	}
	fcmToken = strings.TrimSpace(fcmToken)
	if fcmToken == "" {
		return
	}
	payload := map[string]interface{}{
		"to": fcmToken,
		"notification": map[string]string{
			"title": titulo,
			"body":  mensaje,
		},
		"data": map[string]string{
			"tipo": "solicitud_sangre",
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("FCM: no se pudo armar el push: %v", err)
		return
	}
	req, err := http.NewRequest(http.MethodPost, fcmAPIURL, bytes.NewReader(body))
	if err != nil {
		log.Printf("FCM: no se pudo crear la petición: %v", err)
		return
	}
	req.Header.Set("Authorization", "key="+key)
	req.Header.Set("Content-Type", "application/json")
	cliente := &http.Client{Timeout: 5 * time.Second}
	resp, err := cliente.Do(req)
	if err != nil {
		log.Printf("FCM: error al enviar el push: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Printf("FCM: el servidor respondió %s al enviar el push", resp.Status)
	}
}

// fcmTokenDeDonante devuelve el token FCM guardado de un donante móvil
// ("" si no tiene).
func fcmTokenDeDonante(usuarioMovilID int) string {
	var tok *string
	if err := database.DB.QueryRow(
		`SELECT fcm_token FROM usuarios_moviles WHERE id = $1`, usuarioMovilID).Scan(&tok); err != nil {
		return ""
	}
	if tok == nil {
		return ""
	}
	return strings.TrimSpace(*tok)
}

// POST /api/donantes/fcm-token — el donante guarda/actualiza el token
// FCM de su dispositivo.
func GuardarFCMToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionMovilExige(w, r)
	if !ok {
		return
	}
	var input struct {
		FCMToken string `json:"fcm_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "Error al leer los datos: "+err.Error(), http.StatusBadRequest)
		return
	}
	token := strings.TrimSpace(input.FCMToken)
	if token == "" {
		http.Error(w, "Se requiere el token FCM", http.StatusBadRequest)
		return
	}
	if _, err := database.DB.Exec(
		`UPDATE usuarios_moviles SET fcm_token = $1 WHERE id = $2`, token, sesion.ID); err != nil {
		http.Error(w, "Error al guardar el token FCM", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"mensaje": "Token FCM guardado"})
}
