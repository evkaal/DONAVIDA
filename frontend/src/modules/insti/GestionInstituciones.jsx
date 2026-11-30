import React, { useState, useEffect } from "react";
import { obtenerUsuarioSesion } from "../../services/sesionService";
import { Sidebar, Navbar } from "../../components/layout";
import ModalAviso from "../../components/common/ModalAviso";
import ModalRegistrarInstitucion from "./ModalRegistrarInsti";
import { getAdminResumen } from "../../services/dashboardService";
import { eliminarInstitucion } from "../../services/usuariosService";
// Reutiliza el estilo del botón "Registrar institución" de Gestión de usuarios.
import "../usuarios/GestionUsuarios.css";

// Módulo Instituciones — solo para el admin general (rol_id 1).
// Antes vivía como una tarjeta dentro del Dashboard; ahora tiene su
// propio espacio: aquí se ven todas las instituciones con todas sus
// opciones (registrar, eliminar). Los datos vienen del mismo resumen
// de admin que usaba el Dashboard (GET /api/admin/resumen).
export default function GestionInstituciones({
  usuario,
  onCambiarModulo,
  onLogout,
}) {
  const userState = usuario || obtenerUsuarioSesion();

  const [instituciones, setInstituciones] = useState([]);
  const [totales, setTotales] = useState(null);
  const [cargando, setCargando] = useState(true);
  const [isModalInstOpen, setIsModalInstOpen] = useState(false);
  // Aviso y confirmación sencillos (modal) en lugar de alert()/confirm().
  const [aviso, setAviso] = useState(null);
  const [confirmacion, setConfirmacion] = useState(null); // { mensaje, onAceptar }

  const cargarResumen = async () => {
    setCargando(true);
    try {
      const resumen = await getAdminResumen();
      if (resumen) {
        setInstituciones(resumen.instituciones || []);
        setTotales(resumen.totales || null);
      }
    } catch (err) {
      console.error("Error al cargar las instituciones:", err);
    } finally {
      setCargando(false);
    }
  };

  useEffect(() => {
    cargarResumen();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const pedirEliminar = (inst) => {
    setConfirmacion({
      titulo: "Eliminar institución",
      mensaje: `¿Estás seguro de eliminar ${inst.nombre}? Solo se puede borrar si no tiene usuarios, unidades ni solicitudes asociadas.`,
      textoAceptar: "Eliminar",
      onAceptar: async () => {
        setConfirmacion(null);
        try {
          await eliminarInstitucion(inst.id);
          setAviso({
            titulo: "Institución eliminada",
            mensaje: `La institución ${inst.nombre} se eliminó con éxito.`,
          });
          await cargarResumen();
        } catch (err) {
          const msg = err?.response?.data;
          setAviso({
            titulo: "No se pudo eliminar",
            mensaje:
              typeof msg === "string" && msg
                ? msg
                : "No se pudo eliminar la institución.",
          });
        }
      },
    });
  };

  return (
    <div className="dona-page-wrapper" style={{ width: "100%" }}>
      <Sidebar
        usuario={usuario}
        moduloActivo="instituciones"
        onCambiarModulo={onCambiarModulo}
        onLogout={onLogout}
      />
      <div className="dona-main-area" style={{ width: "100%", margin: 0 }}>
        <Navbar usuario={usuario} />

        <main className="dona-content-body">
          <section style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", marginBottom: "24px", flexWrap: "wrap", gap: "12px" }}>
            <div>
              <h1 style={{ margin: "0 0 4px 0", fontSize: "1.6rem", color: "#1e293b", fontWeight: "700" }}>Instituciones</h1>
              <p style={{ margin: 0, fontSize: "0.95rem", color: "#64748b" }}>
                Todas las instituciones registradas: usuarios, unidades disponibles y solicitudes pendientes
              </p>
            </div>
            <button
              type="button"
              className="btn-open-modal-register"
              style={{ backgroundColor: "#1e293b" }}
              onClick={() => setIsModalInstOpen(true)}
            >
              <span>🏥</span>
              <span>Registrar institución</span>
            </button>
          </section>

          {/* TARJETAS KPI (mismo estilo que el Dashboard: icono, número en negrita y subtítulo) */}
          <section style={{ display: "grid", gridTemplateColumns: "repeat(3, 1fr)", gap: "16px", marginBottom: "24px" }}>
            <div className="dash-kpi-card">
              <div className="dash-kpi-top">
                <span className="dash-kpi-title">Instituciones registradas</span>
                <div className="dash-kpi-icon-badge badge-blue-subtle">
                  <img src="/assets/iconos_registroU/edificio.png" alt="Instituciones" className="dash-nav-icon-img" />
                </div>
              </div>
              <div className="dash-kpi-value-area">
                <h3 className="dash-kpi-number">{totales ? totales.instituciones : "—"}</h3>
              </div>
              <div className="dash-kpi-footer">
                <span className="dash-kpi-subtext-muted">Hospitales y bancos de sangre</span>
              </div>
            </div>
            <div className="dash-kpi-card">
              <div className="dash-kpi-top">
                <span className="dash-kpi-title">Unidades disponibles</span>
                <div className="dash-kpi-icon-badge badge-red-subtle">
                  <img src="/assets/iconos_dash/sangre.png" alt="Unidades disponibles" className="dash-nav-icon-img" />
                </div>
              </div>
              <div className="dash-kpi-value-area">
                <h3 className="dash-kpi-number">{totales ? totales.unidadesDisponibles : "—"}</h3>
              </div>
              <div className="dash-kpi-footer">
                <span className="dash-kpi-subtext-muted">En toda la red</span>
              </div>
            </div>
            <div className="dash-kpi-card">
              <div className="dash-kpi-top">
                <span className="dash-kpi-title">Solicitudes pendientes</span>
                <div className="dash-kpi-icon-badge badge-orange-subtle">
                  <img src="/assets/iconos_dash/bandeja.png" alt="Solicitudes pendientes" className="dash-nav-icon-img" />
                </div>
              </div>
              <div className="dash-kpi-value-area">
                <h3 className="dash-kpi-number">{totales ? totales.solicitudesPendientes : "—"}</h3>
              </div>
              <div className="dash-kpi-footer">
                <span className="dash-kpi-subtext-muted">En toda la red</span>
              </div>
            </div>
          </section>

          {/* LISTA DE INSTITUCIONES */}
          <section className="dash-card">
            <div className="dash-card-header">
              <div>
                <h2 className="dash-card-title">Todas las instituciones</h2>
                <p className="dash-card-subtitle">Usuarios, unidades y solicitudes por institución</p>
              </div>
            </div>
            <div className="dash-requests-body" style={{ padding: "8px 0" }}>
              {cargando && instituciones.length === 0 ? (
                <span style={{ color: "#64748b", fontSize: "0.9rem" }}>Cargando instituciones...</span>
              ) : instituciones.length === 0 ? (
                <span style={{ color: "#64748b", fontSize: "0.9rem" }}>No hay instituciones registradas.</span>
              ) : (
                instituciones.map((inst) => (
                  <div key={inst.id} style={{ display: "flex", alignItems: "center", justifyContent: "space-between", padding: "12px 0", borderBottom: "1px solid #f1f5f9", gap: "12px", flexWrap: "wrap" }}>
                    <div>
                      <h4 style={{ margin: "0 0 2px 0", fontSize: "0.95rem", color: "#1e293b", fontWeight: "600" }}>{inst.nombre}</h4>
                      <span style={{ fontSize: "0.85rem", color: "#64748b" }}>
                        {inst.usuarios} usuarios · {inst.unidadesDisponibles} unidades disponibles
                      </span>
                    </div>
                    <div style={{ display: "flex", alignItems: "center", gap: "8px" }}>
                      <div style={{ display: "flex", alignItems: "center", backgroundColor: inst.solicitudesPendientes > 0 ? "#fef3c7" : "#dcfce7", color: inst.solicitudesPendientes > 0 ? "#b45309" : "#15803d", padding: "4px 12px", borderRadius: "20px", fontSize: "0.85rem", fontWeight: "600", gap: "6px" }}>
                        {inst.solicitudesPendientes} pendientes
                      </div>
                      <button
                        type="button"
                        onClick={() => pedirEliminar(inst)}
                        title="Eliminar institución (solo si no tiene usuarios, unidades ni solicitudes)"
                        style={{ background: "none", border: "1px solid #fecaca", color: "#dc2626", borderRadius: "8px", padding: "4px 10px", fontSize: "0.85rem", fontWeight: "600", cursor: "pointer" }}
                      >
                        Eliminar
                      </button>
                    </div>
                  </div>
                ))
              )}
            </div>
          </section>
        </main>
      </div>

      {/* MODAL DE REGISTRO DE INSTITUCIÓN */}
      <ModalRegistrarInstitucion
        isOpen={isModalInstOpen}
        onClose={() => setIsModalInstOpen(false)}
        onSaveSuccess={() => {
          cargarResumen();
          setIsModalInstOpen(false);
        }}
      />

      {/* Aviso y confirmación sencillos (modal) en lugar de alert()/confirm() */}
      <ModalAviso
        isOpen={!!aviso}
        titulo={aviso?.titulo || "Aviso"}
        mensaje={aviso?.mensaje}
        onClose={() => setAviso(null)}
      />
      <ModalAviso
        isOpen={!!confirmacion}
        tipo="confirmacion"
        titulo={confirmacion?.titulo || "Confirmar"}
        mensaje={confirmacion?.mensaje}
        textoAceptar={confirmacion?.textoAceptar || "Aceptar"}
        onAceptar={() => {
          const accion = confirmacion?.onAceptar;
          setConfirmacion(null);
          if (accion) accion();
        }}
        onClose={() => setConfirmacion(null)}
      />
    </div>
  );
}
