package handlers

import (
	"database/sql"
	"donavida-backend/internal/database"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
)

// ---------------------------------------------------------------------------
// Aviso a donantes por stock bajo (corrección 5).
//
// Cuando el stock de un tipo de sangre entra en mínimos, los donantes
// móviles de ese tipo reciben una solicitud ("Se necesita sangre") en la
// app. Reglas:
//
//   - Disparador: el total de unidades disponibles de ese tipo de sangre
//     en toda la red (todas las instituciones, todos los hemocomponentes)
//     está en mínimos: 5 o menos (el mínimo por defecto del sistema).
//     El stock 0 entra aquí: es el caso más urgente, no se salta.
//   - Destinatarios: solo donantes móviles (usuarios_moviles) con ese
//     tipo de sangre que NUNCA han donado (sin filas en donaciones).
//     Un donante que ya donó está en su periodo de espera (regla de
//     aptitud) y no se le pide donar de nuevo.
//   - Sin spam: a un donante no se le crea otro aviso del mismo tipo
//     mientras tenga uno sin leer.
//   - El aviso usa el tipo de alerta "solicitud_sangre", que la app ya
//     muestra como "Se necesita sangre" (bloodAlert). No hay que tocar
//     la app.
//
// Tres momentos en los que se revisa:
//   (a) Al registrarse un donante nuevo: si su tipo de sangre está bajo,
//       se le avisa de una vez.
//   (b) Al registrar una salida de unidad: si con esa salida el stock de
//       ese tipo acaba de entrar en mínimos (antes estaba por encima),
//       se avisa a todos los donantes de ese tipo que nunca han donado.
//   (c) El admin general puede correr la revisión para todos los tipos
//       con POST /api/admin/notificar-stock-bajo (sirve para avisar de
//       los tipos que YA estaban en mínimos, incluido el stock 0, y para
//       reintentar después).
// ---------------------------------------------------------------------------

// umbralStockBajoDonante es el total de unidades disponibles de un tipo de
// sangre en toda la red a partir del cual se considera bajo. El mínimo por
// defecto del sistema es 5 por combinación (institución, tipo,
// hemocomponente); aquí se aplica al total de la red para el donante.
const umbralStockBajoDonante = 5

// stockDisponibleTotalPorTipoSangre cuenta las unidades disponibles de un
// tipo de sangre en toda la red (todas las instituciones y hemocomponentes).
func stockDisponibleTotalPorTipoSangre(tipoSangreID int) int {
	var total int
	err := database.DB.QueryRow(`
		SELECT COUNT(h.id) FROM hemocomponentes h
		JOIN estados_hemocomponente e ON h.estado_id = e.id
		WHERE e.nombre ILIKE 'disponible' AND h.tipo_sangre_id = $1`,
		tipoSangreID).Scan(&total)
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo contar el stock del tipo %d: %v", tipoSangreID, err)
		return -1
	}
	return total
}

// tipoSangreNombrePorID devuelve el nombre ("A+", "O-", ...) de un tipo
// de sangre por su id.
func tipoSangreNombrePorID(tipoSangreID int) (string, bool) {
	var nombre string
	err := database.DB.QueryRow(
		`SELECT grupo_abo || factor_rh FROM tipos_sangre WHERE id = $1`,
		tipoSangreID).Scan(&nombre)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(nombre), true
}

// tipoSangreIDPorNombre devuelve el id de un tipo de sangre por su nombre
// ("A+", "O-", ...).
func tipoSangreIDPorNombre(nombre string) (int, bool) {
	nombre = strings.TrimSpace(nombre)
	if nombre == "" {
		return 0, false
	}
	var id int
	err := database.DB.QueryRow(
		`SELECT id FROM tipos_sangre WHERE grupo_abo || factor_rh = $1`,
		nombre).Scan(&id)
	if err != nil {
		return 0, false
	}
	return id, true
}

// donanteYaAvisadoStockBajo dice si el donante ya tiene un aviso de
// "solicitud_sangre" sin leer (para no avisarle dos veces lo mismo).
func donanteYaAvisadoStockBajo(usuarioMovilID int) bool {
	var n int
	err := database.DB.QueryRow(`
		SELECT COUNT(*) FROM notificaciones n
		JOIN alertas a ON n.alerta_id = a.id
		JOIN tipos_alerta ta ON a.tipo_alerta_id = ta.id
		WHERE n.usuario_movil_id = $1 AND ta.nombre = 'solicitud_sangre' AND n.leida = false`,
		usuarioMovilID).Scan(&n)
	if err != nil {
		return false
	}
	return n > 0
}

// donanteHaDonado dice si el donante móvil ya tiene al menos una donación
// registrada.
func donanteHaDonado(usuarioMovilID int) bool {
	var n int
	err := database.DB.QueryRow(
		`SELECT COUNT(*) FROM donaciones WHERE usuario_movil_id = $1`,
		usuarioMovilID).Scan(&n)
	if err != nil {
		return false
	}
	return n > 0
}

// institucionConMenosStock devuelve la institución con menos unidades
// disponibles de ese tipo de sangre (la que más lo necesita). La alerta
// se atribuye a ella; el donante solo ve el mensaje con su tipo de sangre.
func institucionConMenosStock(tipoSangreID int) (int, bool) {
	var id sql.NullInt64
	err := database.DB.QueryRow(`
		SELECT i.id FROM instituciones i
		ORDER BY (
			SELECT COUNT(*) FROM hemocomponentes h
			JOIN estados_hemocomponente e ON h.estado_id = e.id
			WHERE h.institucion_id = i.id AND h.tipo_sangre_id = $1
			AND e.nombre ILIKE 'disponible'
		) ASC, i.id ASC
		LIMIT 1`, tipoSangreID).Scan(&id)
	if err != nil || !id.Valid {
		return 0, false
	}
	return int(id.Int64), true
}

// crearAvisoStockBajoMovil crea la alerta + notificación "Se necesita
// sangre tipo X" para un donante móvil. Devuelve true si se creó.
func crearAvisoStockBajoMovil(usuarioMovilID int, tipoSangreNombre string, tipoSangreID int) bool {
	instID, ok := institucionConMenosStock(tipoSangreID)
	if !ok {
		log.Printf("Aviso stock bajo: no hay institución para atribuir el aviso del tipo %s", tipoSangreNombre)
		return false
	}
	tipoID, err := findOrCreateTipoAlerta("solicitud_sangre", "Se necesita sangre de ese tipo: stock en mínimos")
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo resolver el tipo de alerta: %v", err)
		return false
	}
	mensaje := fmt.Sprintf("Se necesita sangre tipo %s. El stock de tu tipo de sangre está en mínimos. ¡Dona y ayuda a salvar vidas!", tipoSangreNombre)
	var alertaID int
	err = database.DB.QueryRow(
		`INSERT INTO alertas (tipo_alerta_id, institucion_id, mensaje) VALUES ($1, $2, $3) RETURNING id`,
		tipoID, instID, mensaje).Scan(&alertaID)
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo crear la alerta: %v", err)
		return false
	}
	if _, err := database.DB.Exec(
		`INSERT INTO notificaciones (alerta_id, usuario_movil_id) VALUES ($1, $2)`,
		alertaID, usuarioMovilID); err != nil {
		log.Printf("Aviso stock bajo: no se pudo crear la notificación para el donante %d: %v", usuarioMovilID, err)
		return false
	}
	// Push (FCM): si el donante tiene token, el aviso le llega aunque
	// tenga la app cerrada. Best-effort, en goroutine.
	if tok := fcmTokenDeDonante(usuarioMovilID); tok != "" {
		titulo := fmt.Sprintf("Se necesita sangre tipo %s", tipoSangreNombre)
		go enviarPushFCM(tok, titulo, mensaje)
	}
	return true
}

// notificarDonanteNuevoSiStockBajo avisa a un donante recién registrado si
// su tipo de sangre está bajo en stock. Best-effort: nunca rompe el registro.
func notificarDonanteNuevoSiStockBajo(usuarioMovilID int, tipoSangreNombre string) {
	tipoID, ok := tipoSangreIDPorNombre(tipoSangreNombre)
	if !ok {
		return
	}
	total := stockDisponibleTotalPorTipoSangre(tipoID)
	if total < 0 || total > umbralStockBajoDonante {
		return
	}
	if donanteYaAvisadoStockBajo(usuarioMovilID) {
		return
	}
	if crearAvisoStockBajoMovil(usuarioMovilID, tipoSangreNombre, tipoID) {
		log.Printf("Aviso stock bajo: donante nuevo %d (%s) avisado, stock total %d", usuarioMovilID, tipoSangreNombre, total)
	}
}

// revisarStockBajoTrasSalida se llama después de registrar una salida de
// unidad. Si con esa salida el stock de ese tipo acaba de entrar en
// mínimos (antes estaba por encima), avisa a todos los donantes de ese
// tipo que nunca han donado. Si ya estaba bajo, no se repite el aviso.
func revisarStockBajoTrasSalida(tipoSangreID int) {
	total := stockDisponibleTotalPorTipoSangre(tipoSangreID)
	if total < 0 || total > umbralStockBajoDonante {
		return
	}
	// La salida quitó 1 unidad: si antes había más del umbral, es que
	// acaba de entrar en mínimos. Si antes ya estaba bajo, no es un
	// cambio nuevo (el aviso ya se dio o lo cubre el endpoint admin).
	if total+1 <= umbralStockBajoDonante {
		return
	}
	nombre, ok := tipoSangreNombrePorID(tipoSangreID)
	if !ok {
		return
	}
	notificados := notificarDonantesTipoStockBajo(tipoSangreID, nombre)
	log.Printf("Aviso stock bajo: tipo %s entró en mínimos (stock total %d), %d donantes avisados", nombre, total, notificados)
}

// notificarDonantesTipoStockBajo avisa a todos los donantes móviles activos
// de ese tipo de sangre que nunca han donado y no tienen ya un aviso sin
// leer. Devuelve cuántos avisos creó.
func notificarDonantesTipoStockBajo(tipoSangreID int, tipoSangreNombre string) int {
	rows, err := database.DB.Query(`
		SELECT um.id FROM usuarios_moviles um
		WHERE um.tipo_sangre = $1 AND um.estado = true
		AND NOT EXISTS (SELECT 1 FROM donaciones d WHERE d.usuario_movil_id = um.id)
		AND NOT EXISTS (
			SELECT 1 FROM notificaciones n
			JOIN alertas a ON n.alerta_id = a.id
			JOIN tipos_alerta ta ON a.tipo_alerta_id = ta.id
			WHERE n.usuario_movil_id = um.id AND ta.nombre = 'solicitud_sangre' AND n.leida = false
		)`,
		tipoSangreNombre)
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo listar donantes del tipo %s: %v", tipoSangreNombre, err)
		return 0
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var donanteID int
		if err := rows.Scan(&donanteID); err != nil {
			continue
		}
		if crearAvisoStockBajoMovil(donanteID, tipoSangreNombre, tipoSangreID) {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// POST /api/admin/notificar-stock-bajo — solo admin general (rol_id 1).
// Revisa todos los tipos de sangre y avisa a los donantes que nunca han
// donado de los tipos que están en mínimos (incluido stock 0). Sirve para
// avisar de los tipos que YA estaban bajos antes de que existiera el aviso
// automático, y para reintentar después. Responde el resumen por tipo.
// ---------------------------------------------------------------------------
func NotificarStockBajoAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if !requireAdminGeneral(w, r) {
		return
	}
	rows, err := database.DB.Query(`SELECT id, grupo_abo || factor_rh AS nombre FROM tipos_sangre ORDER BY id`)
	if err != nil {
		http.Error(w, "Error al listar los tipos de sangre", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	type resultado struct {
		TipoSangre string `json:"tipo_sangre"`
		Stock      int    `json:"stock"`
		EnMinimos  bool   `json:"en_minimos"`
		Notificados int   `json:"notificados"`
	}
	resultados := []resultado{}
	totalNotificados := 0
	for rows.Next() {
		var id int
		var nombre string
		if err := rows.Scan(&id, &nombre); err != nil {
			continue
		}
		total := stockDisponibleTotalPorTipoSangre(id)
		if total < 0 {
			total = 0
		}
		res := resultado{TipoSangre: nombre, Stock: total, EnMinimos: total <= umbralStockBajoDonante}
		if res.EnMinimos {
			res.Notificados = notificarDonantesTipoStockBajo(id, nombre)
			totalNotificados += res.Notificados
		}
		resultados = append(resultados, res)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"mensaje":           "Revisión de stock bajo completada",
		"notificados_total": totalNotificados,
		"tipos":             resultados,
	})
}
