// Package sms envía SMS con la API de Vonage (https://www.vonage.com,
// antes Nexmo) usando SOLO la librería estándar de Go: no agrega
// dependencias nuevas al proyecto, así que el build funciona sin internet.
//
// Configuración (variables de entorno):
//
//	VONAGE_API_KEY    — clave de API de Vonage.
//	VONAGE_API_SECRET — secreto de API de Vonage.
//	VONAGE_FROM       — remitente que ve el destinatario, opcional.
//	  Por defecto "DONAVIDA".
//
// Sin clave o secreto, Send devuelve un error claro sin intentar nada.
//
// Nota: la cuenta gratuita de Vonage solo envía a números verificados
// y agrega un aviso de demo al texto. Para enviar a cualquier donante
// hay que verificar el número o usar una cuenta de pago.
//
// Normalización del teléfono (México, E.164): se quitan espacios,
// guiones, paréntesis y el '+' inicial, y se dejan solo los dígitos.
// Si quedan 10 dígitos (número local mexicano) se antepone "521"
// (código de país 52 + 1 de móvil). Si son 12 dígitos que empiezan
// con "52" se inserta el "1" (521 + los 10 dígitos). Si ya son 13
// dígitos que empiezan con "521" se usa tal cual. Cualquier otra
// cosa es error.
package sms

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const vonageAPIURL = "https://rest.nexmo.com/sms/json"

// from devuelve el remitente configurado o "DONAVIDA".
func from() string {
	if v := strings.TrimSpace(os.Getenv("VONAGE_FROM")); v != "" {
		return v
	}
	return "DONAVIDA"
}

// normalizarTelefono convierte un teléfono mexicano a E.164 (521 + 10
// dígitos). Ver el comentario del paquete para las reglas exactas.
func normalizarTelefono(to string) (string, error) {
	limpio := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", "+", "").Replace(strings.TrimSpace(to))
	var digitos strings.Builder
	for _, r := range limpio {
		if r >= '0' && r <= '9' {
			digitos.WriteRune(r)
		}
	}
	d := digitos.String()
	switch {
	case len(d) == 10:
		return "521" + d, nil
	case len(d) == 12 && strings.HasPrefix(d, "52"):
		return "521" + d[2:], nil
	case len(d) == 13 && strings.HasPrefix(d, "521"):
		return d, nil
	default:
		return "", fmt.Errorf("teléfono inválido para SMS: %q (se esperan 10 dígitos mexicanos)", to)
	}
}

// Send envía un SMS con Vonage (POST /sms/json, form-urlencoded).
// Devuelve error si la clave/secreto no están configurados, si el
// teléfono no es válido, si Vonage no responde o si responde con un
// error (status distinto de "0" en messages[0]).
func Send(to, texto string) error {
	key := strings.TrimSpace(os.Getenv("VONAGE_API_KEY"))
	secret := strings.TrimSpace(os.Getenv("VONAGE_API_SECRET"))
	if key == "" || secret == "" {
		return errors.New("VONAGE_API_KEY o VONAGE_API_SECRET no configuradas en el .env del servidor")
	}
	numero, err := normalizarTelefono(to)
	if err != nil {
		return err
	}
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return errors.New("texto del SMS vacío")
	}

	form := url.Values{}
	form.Set("api_key", key)
	form.Set("api_secret", secret)
	form.Set("from", from())
	form.Set("to", numero)
	form.Set("text", texto)

	req, err := http.NewRequest(http.MethodPost, vonageAPIURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("no se pudo crear la petición a Vonage: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("no se pudo contactar a Vonage: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Vonage respondió %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var res struct {
		Messages []struct {
			Status    string `json:"status"`
			ErrorText string `json:"error-text"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return fmt.Errorf("no se pudo leer la respuesta de Vonage: %w", err)
	}
	if len(res.Messages) == 0 {
		return errors.New("Vonage no devolvió ningún mensaje en la respuesta")
	}
	m := res.Messages[0]
	if m.Status != "0" {
		if m.ErrorText != "" {
			return fmt.Errorf("Vonage rechazó el SMS (status %s): %s", m.Status, m.ErrorText)
		}
		return fmt.Errorf("Vonage rechazó el SMS (status %s)", m.Status)
	}
	return nil
}
