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
//   - Disparador: un tipo de sangre está en mínimos cuando se cumple
//     ALGUNA de estas dos condiciones:
//     (1) el total de unidades disponibles de ese tipo en toda la red
//     (todas las instituciones, todos los hemocomponentes) es 5 o
//     menos (el mínimo por defecto del sistema). El stock 0 entra
//     aquí: es el caso más urgente, no se salta.
//     (2) ALGUNA institución no tiene ninguna unidad disponible de ese
//     tipo (0 unidades). El total de la red puede estar sano y aun así
//     haber instituciones vacías; en ese caso también se avisa, y el
//     mensaje nombra a la institución que más lo necesita para que el
//     donante sepa a dónde ir.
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

// stockDisponibleInstitucionPorTipo cuenta las unidades disponibles de
// un tipo de sangre en UNA institución.
func stockDisponibleInstitucionPorTipo(institucionID int, tipoSangreID int) int {
	var total int
	err := database.DB.QueryRow(`
		SELECT COUNT(h.id) FROM hemocomponentes h
		JOIN estados_hemocomponente e ON h.estado_id = e.id
		WHERE e.nombre ILIKE 'disponible' AND h.institucion_id = $1 AND h.tipo_sangre_id = $2`,
		institucionID, tipoSangreID).Scan(&total)
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo contar el stock del tipo %d en la institución %d: %v", tipoSangreID, institucionID, err)
		return -1
	}
	return total
}

// institucionesEnMinimosPorTipo cuenta cuántas instituciones tienen su
// stock de ese tipo de sangre en mínimos (5 o menos unidades
// disponibles, incluido 0). Sirve para detectar el caso que el total
// de la red no ve: la red puede tener 90 unidades de un tipo y aun así
// haber instituciones en mínimos de ese tipo.
func institucionesEnMinimosPorTipo(tipoSangreID int) int {
	var n int
	err := database.DB.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT i.id FROM instituciones i
			WHERE (
				SELECT COUNT(*) FROM hemocomponentes h
				JOIN estados_hemocomponente e ON h.estado_id = e.id
				WHERE h.institucion_id = i.id AND h.tipo_sangre_id = $1
				AND e.nombre ILIKE 'disponible'
			) <= $2
		) s`, tipoSangreID, umbralStockBajoDonante).Scan(&n)
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo contar instituciones en mínimos del tipo %d: %v", tipoSangreID, err)
		return 0
	}
	return n
}

// tipoEnMinimosParaAviso dice si un tipo de sangre está en mínimos para
// avisar a los donantes. Es verdad cuando se cumple ALGUNA de estas dos:
// (1) el total de la red es 5 o menos, o (2) alguna institución tiene
// su stock de ese tipo en mínimos (5 o menos, incluido 0). Devuelve el
// total de la red, si está en mínimos y cuántas instituciones están en
// mínimos de ese tipo.
func tipoEnMinimosParaAviso(tipoSangreID int) (total int, enMinimos bool, sinStock int) {
	total = stockDisponibleTotalPorTipoSangre(tipoSangreID)
	if total < 0 {
		total = 0
	}
	sinStock = institucionesEnMinimosPorTipo(tipoSangreID)
	if total <= umbralStockBajoDonante || sinStock > 0 {
		return total, true, sinStock
	}
	return total, false, sinStock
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

// donanteYaAvisadoStockBajoInstitucion dice si el donante ya tiene un
// aviso de "solicitud_sangre" sin leer para ESA institución (para no
// avisarle dos veces de la misma institución, pero sí de otra distinta).
func donanteYaAvisadoStockBajoInstitucion(usuarioMovilID int, institucionID int) bool {
	var n int
	err := database.DB.QueryRow(`
		SELECT COUNT(*) FROM notificaciones n
		JOIN alertas a ON n.alerta_id = a.id
		JOIN tipos_alerta ta ON a.tipo_alerta_id = ta.id
		WHERE n.usuario_movil_id = $1 AND ta.nombre = 'solicitud_sangre' AND n.leida = false
		AND a.institucion_id = $2`,
		usuarioMovilID, institucionID).Scan(&n)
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

// institucionesEnMinimosDetalle devuelve TODAS las instituciones que
// tienen su stock de ese tipo de sangre en mínimos (5 o menos unidades
// disponibles, incluido 0), con su id, nombre y cuántas tienen. Cada
// una genera su propio aviso, para que el donante reciba una
// notificación por institución y pueda elegir a cuál ir.
func institucionesEnMinimosDetalle(tipoSangreID int) []struct {
	ID       int
	Nombre   string
	Cantidad int
} {
	rows, err := database.DB.Query(`
		SELECT i.id, i.nombre, (
			SELECT COUNT(*) FROM hemocomponentes h
			JOIN estados_hemocomponente e ON h.estado_id = e.id
			WHERE h.institucion_id = i.id AND h.tipo_sangre_id = $1
			AND e.nombre ILIKE 'disponible'
		) AS cant FROM instituciones i
		WHERE (
			SELECT COUNT(*) FROM hemocomponentes h
			JOIN estados_hemocomponente e ON h.estado_id = e.id
			WHERE h.institucion_id = i.id AND h.tipo_sangre_id = $1
			AND e.nombre ILIKE 'disponible'
		) <= $2
		ORDER BY cant ASC, i.nombre ASC`, tipoSangreID, umbralStockBajoDonante)
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo listar instituciones en mínimos del tipo %d: %v", tipoSangreID, err)
		return nil
	}
	defer rows.Close()
	var lista []struct {
		ID       int
		Nombre   string
		Cantidad int
	}
	for rows.Next() {
		var inst struct {
			ID       int
			Nombre   string
			Cantidad int
		}
		if err := rows.Scan(&inst.ID, &inst.Nombre, &inst.Cantidad); err != nil {
			continue
		}
		lista = append(lista, inst)
	}
	return lista
}

// crearAvisoStockBajoMovil crea las alertas + notificaciones "Se necesita
// sangre tipo X" para un donante móvil. Devuelve cuántas creó.
// Una notificación POR CADA institución que tiene su stock de ese tipo
// en mínimos (5 o menos, incluido 0); cada una nombra a su institución
// y dice si no tiene ninguna o si tiene pocas, para que el donante
// elija a cuál ir. Si ninguna institución está en mínimos pero el total
// de la red sí, crea UNA genérica. No repite un aviso sin leer de la
// misma institución.
func crearAvisoStockBajoMovil(usuarioMovilID int, tipoSangreNombre string, tipoSangreID int) int {
	tipoID, err := findOrCreateTipoAlerta("solicitud_sangre", "Se necesita sangre de ese tipo: stock en mínimos")
	if err != nil {
		log.Printf("Aviso stock bajo: no se pudo resolver el tipo de alerta: %v", err)
		return 0
	}
	enMinimos := institucionesEnMinimosDetalle(tipoSangreID)
	creados := 0
	if len(enMinimos) == 0 {
		// Ninguna institución en mínimos, pero el total de la red
		// sí: un aviso genérico (y solo uno, si no tiene ya uno sin
		// leer), atribuido a la institución con menos stock de ese
		// tipo (alertas.institucion_id es NOT NULL con FK, no admite 0).
		if donanteYaAvisadoStockBajo(usuarioMovilID) {
			return 0
		}
		instID := institucionConMenosStockID(tipoSangreID)
		if instID == 0 {
			return 0
		}
		if crearUnAvisoStockBajo(usuarioMovilID, tipoID, tipoSangreNombre, instID, "", -1) {
			creados = 1
		}
		return creados
	}
	for _, inst := range enMinimos {
		if donanteYaAvisadoStockBajoInstitucion(usuarioMovilID, inst.ID) {
			continue
		}
		if crearUnAvisoStockBajo(usuarioMovilID, tipoID, tipoSangreNombre, inst.ID, inst.Nombre, inst.Cantidad) {
			creados++
		}
	}
	return creados
}

// institucionConMenosStockID devuelve la institución con menos unidades
// disponibles de ese tipo de sangre (la que más lo necesita). Se usa
// para atribuir el aviso genérico cuando ninguna institución está en 0.
func institucionConMenosStockID(tipoSangreID int) int {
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
		return 0
	}
	return int(id.Int64)
}

// crearUnAvisoStockBajo crea UNA alerta + notificación "Se necesita
// sangre" para un donante. Si institucionNombre no es vacío el mensaje
// nombra a esa institución: si cantidad es 0 dice que no tiene ninguna;
// si tiene pocas (pero más de 0) dice cuántas le quedan. Si el nombre
// es vacío, el mensaje es genérico (stock en mínimos). institucionID
// siempre es una institución real (alertas.institucion_id es NOT NULL
// con FK). cantidad -1 = genérico, sin contar.
func crearUnAvisoStockBajo(usuarioMovilID int, tipoAlertaID int, tipoSangreNombre string, institucionID int, institucionNombre string, cantidad int) bool {
	var mensaje string
	if institucionNombre != "" && cantidad == 0 {
		mensaje = fmt.Sprintf("Se necesita sangre tipo %s. %s no tiene unidades de tu tipo de sangre. ¡Dona y ayuda a salvar vidas!", tipoSangreNombre, institucionNombre)
	} else if institucionNombre != "" {
		mensaje = fmt.Sprintf("Se necesita sangre tipo %s. %s tiene pocas unidades de tu tipo de sangre (solo %d). ¡Dona y ayuda a salvar vidas!", tipoSangreNombre, institucionNombre, cantidad)
	} else {
		mensaje = fmt.Sprintf("Se necesita sangre tipo %s. El stock de tu tipo de sangre está en mínimos. ¡Dona y ayuda a salvar vidas!", tipoSangreNombre)
	}
	var alertaID int
	err := database.DB.QueryRow(
		`INSERT INTO alertas (tipo_alerta_id, institucion_id, mensaje) VALUES ($1, $2, $3) RETURNING id`,
		tipoAlertaID, institucionID, mensaje).Scan(&alertaID)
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
	total, enMinimos, sinStock := tipoEnMinimosParaAviso(tipoID)
	if !enMinimos {
		return
	}
	if creados := crearAvisoStockBajoMovil(usuarioMovilID, tipoSangreNombre, tipoID); creados > 0 {
		log.Printf("Aviso stock bajo: donante nuevo %d (%s) avisado con %d avisos, stock total %d, instituciones sin stock %d", usuarioMovilID, tipoSangreNombre, creados, total, sinStock)
	}
}

// revisarStockBajoTrasSalida se llama después de registrar una salida de
// unidad. Si con esa salida el stock de ese tipo acaba de entrar en
// mínimos (antes estaba por encima) —ya sea el total de la red o el de
// la institución de donde salió la unidad—, avisa a todos los donantes
// de ese tipo que nunca han donado. Si ya estaba bajo, no se repite el
// aviso (el anti-spam por institución lo cubre).
func revisarStockBajoTrasSalida(tipoSangreID int, institucionID int) {
	// La salida quitó 1 unidad: si antes había más del umbral, es que
	// acaba de entrar en mínimos. Si antes ya estaba bajo, no es un
	// cambio nuevo (el aviso ya se dio o lo cubre el endpoint admin).
	entroRed := false
	if total := stockDisponibleTotalPorTipoSangre(tipoSangreID); total >= 0 && total <= umbralStockBajoDonante && total+1 > umbralStockBajoDonante {
		entroRed = true
	}
	entroInst := false
	if institucionID != 0 {
		if cant := stockDisponibleInstitucionPorTipo(institucionID, tipoSangreID); cant >= 0 && cant <= umbralStockBajoDonante && cant+1 > umbralStockBajoDonante {
			entroInst = true
		}
	}
	if !entroRed && !entroInst {
		return
	}
	nombre, ok := tipoSangreNombrePorID(tipoSangreID)
	if !ok {
		return
	}
	notificados := notificarDonantesTipoStockBajo(tipoSangreID, nombre)
	log.Printf("Aviso stock bajo: tipo %s entró en mínimos (red: %v, institución %d: %v), %d donantes avisados", nombre, entroRed, institucionID, entroInst, notificados)
}

// notificarDonantesTipoStockBajo avisa a todos los donantes móviles activos
// de ese tipo de sangre que nunca han donado. Cada donante recibe UNA
// notificación por cada institución en mínimos de su tipo (5 o menos,
// incluido 0), con el anti-spam por institución dentro de
// crearAvisoStockBajoMovil, que no repite un aviso sin leer de la misma
// institución. Devuelve cuántos donantes recibieron al menos un aviso nuevo.
func notificarDonantesTipoStockBajo(tipoSangreID int, tipoSangreNombre string) int {
	rows, err := database.DB.Query(`
		SELECT um.id FROM usuarios_moviles um
		WHERE um.tipo_sangre = $1 AND um.estado = true
		AND NOT EXISTS (SELECT 1 FROM donaciones d WHERE d.usuario_movil_id = um.id)`,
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
		if crearAvisoStockBajoMovil(donanteID, tipoSangreNombre, tipoSangreID) > 0 {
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
		InstitucionesSinStock int `json:"instituciones_sin_stock"`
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
		total, enMinimos, sinStock := tipoEnMinimosParaAviso(id)
		res := resultado{TipoSangre: nombre, Stock: total, EnMinimos: enMinimos, InstitucionesSinStock: sinStock}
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
