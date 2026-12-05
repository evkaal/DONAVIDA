package handlers

import (
	"database/sql"
	"donavida-backend/internal/database"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// notificarInstitucionTx persiste la alerta y una notificación para cada
// usuario web activo de la institución dentro de la misma transacción.
func notificarInstitucionTx(tx *sql.Tx, tipo, descripcion string, institucionID, solicitudID int, mensaje string) error {
	var tipoID int
	err := tx.QueryRow(`
		INSERT INTO tipos_alerta (nombre, descripcion) VALUES ($1, $2)
		ON CONFLICT (nombre) DO UPDATE SET descripcion = EXCLUDED.descripcion
		RETURNING id`, tipo, descripcion).Scan(&tipoID)
	if err != nil {
		return err
	}
	var alertaID int
	err = tx.QueryRow(`
		INSERT INTO alertas (tipo_alerta_id, institucion_id, solicitud_id, mensaje)
		VALUES ($1, $2, $3, $4) RETURNING id`, tipoID, institucionID, solicitudID, mensaje).Scan(&alertaID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`
		INSERT INTO notificaciones (alerta_id, usuario_id)
		SELECT $1, u.id FROM usuarios u
		WHERE u.estado = true AND u.institucion_id = $2
		ON CONFLICT (alerta_id, usuario_id) DO NOTHING`, alertaID, institucionID)
	return err
}

func parseSolicitudID(r *http.Request, prefix string) (int, error) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"), "/")
	if len(parts) < 1 {
		return 0, fmt.Errorf("id faltante")
	}
	return strconv.Atoi(strings.TrimPrefix(strings.ToUpper(parts[0]), "SOL-"))
}

// ResponderSolicitudFisica inicia el despacho reservando unidades en origen.
// Su propiedad y su institución no cambian hasta la confirmación del receptor.
func ResponderSolicitudFisica(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	sesion, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token de autorización requerido", http.StatusUnauthorized)
		return
	}
	if sesion.RolID != 2 || sesion.InstitucionID == nil {
		http.Error(w, "Solo el administrador institucional puede responder solicitudes entrantes", http.StatusForbidden)
		return
	}
	prefix := "/api/solicitudes/entrantes/"
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"), "/")
	if len(parts) != 2 {
		http.Error(w, "Ruta inválida", http.StatusBadRequest)
		return
	}
	numID, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(parts[0]), "SOL-"))
	if err != nil {
		http.Error(w, "ID de solicitud inválido", http.StatusBadRequest)
		return
	}
	action := strings.ToLower(parts[1])
	if action != "aceptar" && action != "rechazar" {
		http.Error(w, "Acción inválida: usa aceptar o rechazar", http.StatusBadRequest)
		return
	}
	instEmisora := *sesion.InstitucionID

	tx, err := database.DB.Begin()
	if err != nil {
		http.Error(w, "No se pudo iniciar la transacción", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	var requester, destino int
	var estado string
	var nombreEmisora, nombreReceptora string
	err = tx.QueryRow(`
		SELECT s.institucion_solicitante_id, COALESCE(s.institucion_receptora_id, 0), LOWER(es.nombre)
		FROM solicitudes_emergencia s JOIN estados_solicitud es ON es.id = s.estado_id
		WHERE s.id = $1 FOR UPDATE OF s`, numID).Scan(&requester, &destino, &estado)
	if err == sql.ErrNoRows {
		http.Error(w, "Solicitud no encontrada", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "No se pudo leer la solicitud", http.StatusInternalServerError)
		return
	}
	if estado != "pendiente" {
		http.Error(w, "La solicitud ya fue atendida", http.StatusConflict)
		return
	}
	if destino != 0 && destino != instEmisora {
		http.Error(w, "Esta solicitud está dirigida a otra institución", http.StatusForbidden)
		return
	}
	_ = tx.QueryRow(`SELECT nombre FROM instituciones WHERE id=$1`, instEmisora).Scan(&nombreEmisora)
	_ = tx.QueryRow(`SELECT nombre FROM instituciones WHERE id=$1`, requester).Scan(&nombreReceptora)

	var estadoID int
	if action == "rechazar" {
		err = tx.QueryRow(`SELECT id FROM estados_solicitud WHERE LOWER(nombre) LIKE '%rechaz%' ORDER BY id LIMIT 1`).Scan(&estadoID)
		if err != nil {
			http.Error(w, "Falta el estado rechazada en estados_solicitud", http.StatusConflict)
			return
		}
		_, err = tx.Exec(`UPDATE solicitudes_emergencia SET estado_id=$1, fecha_cierre=NOW(), usuario_responde_id=$2, institucion_receptora_id=$3 WHERE id=$4`, estadoID, sesion.ID, instEmisora, numID)
		if err == nil {
			err = notificarInstitucionTx(tx, "solicitud_rechazada", "Solicitud rechazada por la institución receptora", requester, numID, fmt.Sprintf("Tu solicitud SOL-%04d fue rechazada por %s", numID, nombreEmisora))
		}
		if err != nil {
			http.Error(w, "No se pudo rechazar la solicitud", http.StatusInternalServerError)
			return
		}
		if err = tx.Commit(); err != nil {
			http.Error(w, "No se pudo confirmar el rechazo", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"id": numID, "estado": "rechazada"})
		return
	}

	var envioID, reservadaID int
	if err = tx.QueryRow(`SELECT id FROM estados_solicitud WHERE LOWER(nombre) IN ('en_envio','en envío') ORDER BY id LIMIT 1`).Scan(&envioID); err != nil {
		http.Error(w, "Falta el estado en_envio; aplica la migración local", http.StatusConflict)
		return
	}
	if err = tx.QueryRow(`SELECT id FROM estados_hemocomponente WHERE LOWER(nombre)='reservada' LIMIT 1`).Scan(&reservadaID); err != nil {
		http.Error(w, "Falta el estado Reservada; aplica la migración local", http.StatusConflict)
		return
	}
	var assignmentState int
	if err = tx.QueryRow(`SELECT id FROM estados_asignacion WHERE LOWER(nombre) LIKE '%envio%' OR LOWER(nombre) LIKE '%envío%' ORDER BY id LIMIT 1`).Scan(&assignmentState); err != nil {
		http.Error(w, "Falta el estado de asignación en_envio; aplica la migración local", http.StatusConflict)
		return
	}
	type detalle struct{ id, tipoID, hemoID, cantidad int }
	rows, err := tx.Query(`SELECT id,tipo_sangre_id,tipo_hemocomponente_id,cantidad FROM solicitud_detalles WHERE solicitud_id=$1 ORDER BY id`, numID)
	if err != nil {
		http.Error(w, "No se pudieron leer los detalles", http.StatusInternalServerError)
		return
	}
	detalles := []detalle{}
	for rows.Next() {
		var d detalle
		if rows.Scan(&d.id, &d.tipoID, &d.hemoID, &d.cantidad) == nil {
			detalles = append(detalles, d)
		}
	}
	rows.Close()
	if len(detalles) == 0 {
		http.Error(w, "La solicitud no contiene unidades", http.StatusConflict)
		return
	}
	for _, d := range detalles {
		unitRows, qerr := tx.Query(`
			SELECT h.id FROM hemocomponentes h JOIN estados_hemocomponente eh ON eh.id=h.estado_id
			WHERE h.institucion_id=$1 AND h.tipo_sangre_id=$2 AND h.tipo_hemocomponente_id=$3 AND LOWER(eh.nombre)='disponible'
			ORDER BY h.fecha_caducidad,h.id LIMIT $4 FOR UPDATE OF h SKIP LOCKED`, instEmisora, d.tipoID, d.hemoID, d.cantidad)
		if qerr != nil {
			http.Error(w, "No se pudieron reservar las unidades", http.StatusInternalServerError)
			return
		}
		ids := []int{}
		for unitRows.Next() {
			var id int
			if unitRows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		unitRows.Close()
		if len(ids) != d.cantidad {
			http.Error(w, fmt.Sprintf("Stock disponible insuficiente (solicitadas %d, disponibles %d)", d.cantidad, len(ids)), http.StatusConflict)
			return
		}
		for _, unitID := range ids {
			if _, err = tx.Exec(`UPDATE hemocomponentes SET estado_id=$1 WHERE id=$2`, reservadaID, unitID); err != nil {
				http.Error(w, "No se pudieron reservar las unidades", http.StatusInternalServerError)
				return
			}
			if _, err = tx.Exec(`INSERT INTO asignaciones_unidades (solicitud_detalle_id,hemocomponente_id,estado_id,usuario_responde_id,fecha_respuesta,fecha_envio) VALUES ($1,$2,$3,$4,NOW(),NOW())`, d.id, unitID, assignmentState, sesion.ID); err != nil {
				http.Error(w, "No se pudo guardar la asignación", http.StatusInternalServerError)
				return
			}
		}
	}
	_, err = tx.Exec(`UPDATE solicitudes_emergencia SET estado_id=$1, usuario_responde_id=$2, institucion_receptora_id=$3, fecha_cierre=NULL WHERE id=$4`, envioID, sesion.ID, instEmisora, numID)
	if err == nil {
		err = notificarInstitucionTx(tx, "solicitud_en_envio", "Solicitud aceptada y en envío", requester, numID, fmt.Sprintf("Tu solicitud SOL-%04d fue aceptada por %s y está en envío", numID, nombreEmisora))
	}
	if err != nil {
		http.Error(w, "No se pudo iniciar el envío", http.StatusInternalServerError)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "No se pudo confirmar el envío", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"id": numID, "estado": "en_envio", "atendidaPor": nombreEmisora, "mensaje": fmt.Sprintf("La solicitud fue aceptada y está en envío hacia %s", nombreReceptora)})
}

type solicitudMia struct {
	ID                   string `json:"id"`
	Estado               string `json:"estado"`
	InstitucionReceptora string `json:"institucionReceptora"`
	AtendidaPor          string `json:"atendidaPor"`
	FechaSolicitud       string `json:"fechaSolicitud"`
	FechaRecepcion       string `json:"fechaRecepcion"`
	Unidades             int    `json:"unidades"`
}

// GetMisSolicitudes lista las solicitudes del usuario para mostrar seguimiento
// y habilitar la confirmación física de recepción.
func GetMisSolicitudes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	s, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token requerido", http.StatusUnauthorized)
		return
	}
	if s.InstitucionID == nil {
		writeJSON(w, http.StatusOK, []solicitudMia{})
		return
	}
	rows, err := database.DB.Query(`
		SELECT q.id,LOWER(e.nombre),COALESCE(dest.nombre,''),COALESCE(src.nombre,''),
		TO_CHAR(q.fecha_solicitud AT TIME ZONE 'America/Mexico_City','DD/MM/YYYY HH24:MI'),
		COALESCE(TO_CHAR(q.fecha_recepcion AT TIME ZONE 'America/Mexico_City','DD/MM/YYYY HH24:MI'),''),
		COALESCE(SUM(d.cantidad),0)
		FROM solicitudes_emergencia q JOIN estados_solicitud e ON e.id=q.estado_id
		LEFT JOIN instituciones dest ON dest.id=q.institucion_receptora_id
		LEFT JOIN usuarios ur ON ur.id=q.usuario_responde_id LEFT JOIN instituciones src ON src.id=ur.institucion_id
		LEFT JOIN solicitud_detalles d ON d.solicitud_id=q.id
		WHERE q.institucion_solicitante_id=$1
		GROUP BY q.id,e.nombre,dest.nombre,src.nombre ORDER BY q.fecha_solicitud DESC LIMIT 100`, *s.InstitucionID)
	if err != nil {
		http.Error(w, "No se pudieron obtener las solicitudes", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	list := []solicitudMia{}
	for rows.Next() {
		var x solicitudMia
		var id int
		if rows.Scan(&id, &x.Estado, &x.InstitucionReceptora, &x.AtendidaPor, &x.FechaSolicitud, &x.FechaRecepcion, &x.Unidades) == nil {
			x.ID = fmt.Sprintf("SOL-%04d", id)
			list = append(list, x)
		}
	}
	writeJSON(w, http.StatusOK, list)
}

// ConfirmarRecepcion transfiere todas las bolsas reservadas en una transacción.
func ConfirmarRecepcion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	s, ok := sesionDesdeToken(r)
	if !ok {
		http.Error(w, "Token requerido", http.StatusUnauthorized)
		return
	}
	if s.InstitucionID == nil {
		http.Error(w, "Usuario sin institución", http.StatusForbidden)
		return
	}
	id, err := parseSolicitudID(r, "/api/solicitudes/")
	if err != nil {
		http.Error(w, "ID inválido", http.StatusBadRequest)
		return
	}
	tx, err := database.DB.Begin()
	if err != nil {
		http.Error(w, "No se pudo iniciar la transacción", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	var requester, source int
	var state string
	var senderName, receiverName string
	err = tx.QueryRow(`SELECT q.institucion_solicitante_id,COALESCE(q.institucion_receptora_id,0),LOWER(e.nombre) FROM solicitudes_emergencia q JOIN estados_solicitud e ON e.id=q.estado_id WHERE q.id=$1 FOR UPDATE OF q`, id).Scan(&requester, &source, &state)
	if err == sql.ErrNoRows {
		http.Error(w, "Solicitud no encontrada", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "No se pudo leer solicitud", http.StatusInternalServerError)
		return
	}
	if requester != *s.InstitucionID {
		http.Error(w, "Solo la institución solicitante puede confirmar la recepción", http.StatusForbidden)
		return
	}
	if state != "en_envio" {
		http.Error(w, "La solicitud no está en envío", http.StatusConflict)
		return
	}
	var receivedID, availableID, assignmentReceivedID int
	if err = tx.QueryRow(`SELECT id FROM estados_solicitud WHERE LOWER(nombre)='recibida' LIMIT 1`).Scan(&receivedID); err != nil {
		http.Error(w, "Falta estado recibida", http.StatusConflict)
		return
	}
	if err = tx.QueryRow(`SELECT id FROM estados_hemocomponente WHERE LOWER(nombre)='disponible' LIMIT 1`).Scan(&availableID); err != nil {
		http.Error(w, "Falta estado Disponible", http.StatusConflict)
		return
	}
	if err = tx.QueryRow(`SELECT id FROM estados_asignacion WHERE LOWER(nombre)='recibida' LIMIT 1`).Scan(&assignmentReceivedID); err != nil {
		http.Error(w, "Falta estado asignación recibida", http.StatusConflict)
		return
	}
	_ = tx.QueryRow(`SELECT nombre FROM instituciones WHERE id=$1`, source).Scan(&senderName)
	_ = tx.QueryRow(`SELECT nombre FROM instituciones WHERE id=$1`, requester).Scan(&receiverName)
	unitRows, err := tx.Query(`SELECT a.hemocomponente_id FROM asignaciones_unidades a JOIN solicitud_detalles d ON d.id=a.solicitud_detalle_id WHERE d.solicitud_id=$1 ORDER BY a.hemocomponente_id FOR UPDATE OF a`, id)
	if err != nil {
		http.Error(w, "No se pudieron consultar las bolsas reservadas", http.StatusInternalServerError)
		return
	}
	unitIDs := []int{}
	for unitRows.Next() {
		var uid int
		if unitRows.Scan(&uid) == nil {
			unitIDs = append(unitIDs, uid)
		}
	}
	unitRows.Close()
	if len(unitIDs) == 0 {
		http.Error(w, "No hay unidades reservadas para recibir", http.StatusConflict)
		return
	}
	for _, uid := range unitIDs {
		res, err := tx.Exec(`UPDATE hemocomponentes SET institucion_id=$1,estado_id=$2 WHERE id=$3 AND institucion_id=$4 AND estado_id=(SELECT id FROM estados_hemocomponente WHERE LOWER(nombre)='reservada')`, requester, availableID, uid, source)
		if err != nil {
			http.Error(w, "No se pudo transferir la unidad", http.StatusInternalServerError)
			return
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			http.Error(w, "La unidad reservada cambió de estado; no se completó la transferencia", http.StatusConflict)
			return
		}
		if _, err = tx.Exec(`UPDATE asignaciones_unidades SET estado_id=$1,fecha_recepcion=NOW() WHERE hemocomponente_id=$2 AND solicitud_detalle_id IN (SELECT id FROM solicitud_detalles WHERE solicitud_id=$3)`, assignmentReceivedID, uid, id); err != nil {
			http.Error(w, "No se actualizó la asignación", http.StatusInternalServerError)
			return
		}
		for _, movement := range []struct {
			institution int
			kind        string
		}{{source, "transferencia_salida"}, {requester, "transferencia_recibida"}} {
			_, err = tx.Exec(`INSERT INTO movimientos_inventario(solicitud_id,hemocomponente_id,institucion_id,tipo_movimiento,usuario_id) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, uid, movement.institution, movement.kind, s.ID)
			if err != nil {
				http.Error(w, "No se registró el movimiento histórico", http.StatusInternalServerError)
				return
			}
		}
	}
	var fechaRecepcion string
	err = tx.QueryRow(`UPDATE solicitudes_emergencia SET estado_id=$1,fecha_recepcion=NOW(),usuario_recepcion_id=$2,fecha_cierre=NOW() WHERE id=$3 RETURNING TO_CHAR(fecha_recepcion AT TIME ZONE 'America/Mexico_City','DD/MM/YYYY HH24:MI')`, receivedID, s.ID, id).Scan(&fechaRecepcion)
	if err == nil {
		err = notificarInstitucionTx(tx, "solicitud_recibida", "Recepción física confirmada", source, id, fmt.Sprintf("La sangre de la solicitud SOL-%04d fue recibida por %s", id, receiverName))
	}
	if err != nil {
		http.Error(w, "No se pudo confirmar la recepción", http.StatusInternalServerError)
		return
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "No se pudo confirmar la transacción", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"id": id, "estado": "recibida", "fechaRecepcion": fechaRecepcion, "mensaje": fmt.Sprintf("La sangre fue recibida por %s", receiverName), "enviadaPor": senderName})
}
