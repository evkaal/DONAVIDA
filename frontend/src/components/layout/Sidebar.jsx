import React from 'react';
import './Sidebar.css';
import { registerUser } from '../../services/authService';

export default function Sidebar({ usuario, moduloActivo = 'dashboard', onCambiarModulo, onLogout }) {
  // Roles 


  // Roles solo por rol_id (1=admin_gen, 2=admin_ins, 3=medico).
  // Sin rol_id ni rol, devuelve '' y NO se asume médico: el Sidebar no
  // muestra secciones de admin y el Navbar no inventa un usuario.
  // El rol_id puede venir como número o como string ("3"), se normaliza.
  const getRolString = (id) => {
    const n = Number(id);
    if (n === 1) return 'admin_gen';
    if (n === 2) return 'admin_ins';
    if (n === 3) return 'medico';
    if (usuario?.rol === 'admin_gen' || usuario?.rol === 'admin_ins' || usuario?.rol === 'medico') return usuario.rol;
    return '';
  };



  const rol = getRolString(usuario?.rol_id);
  const esAdminGen = rol === 'admin_gen';
  const esAdminIns = rol === 'admin_ins';
  const esAdminCual = esAdminGen || esAdminIns;  // cualquier tipo de admin

  // Admin institución ve TODOS los módulos (médico + administración)
  // Admin general ve solo Dashboard, Stock, Histórico + administración
  const verModulosMedico = !esAdminGen;          // médico y admin_ins
  const verAdministracion = esAdminCual;           // ambos tipos de admin

  const handleNavClick = (moduloId) => {
    if (onCambiarModulo) {
      onCambiarModulo(moduloId);
    }
  };

  return (
    <aside className="dona-sidebar">
      <div className="dona-sidebar-top">
        {/* LOGO DE DONAVIDA */}
        <div className="dona-brand-container">
          <img
            src="/assets/donavida_logo2.png"
            alt="DONAVIDA"
            className="dona-brand-logo-img"
          />
        </div>

        <div className="dona-nav-section-title">MÓDULOS</div>

        <ul className="dona-nav-list">
          {/* Dashboard (Común para Médico y Admin) */}
          <li className="dona-nav-item">
            <button
              type="button"
              className={`dona-nav-link ${moduloActivo === 'dashboard' ? 'active' : ''}`}
              onClick={() => handleNavClick('dashboard')}
            >
              <span className="dona-nav-icon">
                <img src="/assets/iconos_sidenavbar/panel-de-control.png" alt="Dashboard" className="dona-nav-icon-img" />
              </span>
              <span className="dona-nav-text">Dashboard</span>
            </button>
          </li>

          {/* Registro de unidades — Médico y Admin institución */}
          {verModulosMedico && (
            <li className="dona-nav-item">
              <button
                type="button"
                className={`dona-nav-link ${moduloActivo === 'registro' ? 'active' : ''}`}
                onClick={() => handleNavClick('registro')}
              >
                <span className="dona-nav-icon">
                  <img src="/assets/iconos_sidenavbar/aplicaciones-anadir.png" alt="Registro de unidades" className="dona-nav-icon-img" />
                </span>
                <span className="dona-nav-text">Registro de unidades</span>
              </button>
            </li>
          )}

          {/* Stock de inventario (Común para Médico y Admin) */}
         <li className="dona-nav-item">
  <button
    type="button"
    className={`dona-nav-link ${moduloActivo === 'stock' ? 'active' : ''}`}
    onClick={() => handleNavClick('stock')}
  >
    <span className="dona-nav-icon">
      <img src="/assets/iconos_sidenavbar/caja-alt.png" alt="Stock de inventario" className="dona-nav-icon-img" />
    </span>
    <span className="dona-nav-text">Stock de inventario</span>
  </button>
</li>

          {/* Histórico (Común para Médico y Admin) */}
          <li className="dona-nav-item">
            <button
              type="button"
              className={`dona-nav-link ${moduloActivo === 'historico' ? 'active' : ''}`}
              onClick={() => handleNavClick('historico')}
            >
              <span className="dona-nav-icon">
                <img src="/assets/iconos_sidenavbar/reloj-tres.png" alt="Histórico" className="dona-nav-icon-img" />
              </span>
              <span className="dona-nav-text">Histórico</span>
            </button>
          </li>

          {/* Solicitud de unidades — Médico y Admin institución */}
          {verModulosMedico && (
            <li className="dona-nav-item">
              <button
                type="button"
                className={`dona-nav-link ${moduloActivo === 'solicitud' ? 'active' : ''}`}
                onClick={() => handleNavClick('solicitud')}
              >
                <span className="dona-nav-icon">
                  <img src="/assets/iconos_sidenavbar/avion-de-papel.png" alt="Solicitud de unidades" className="dona-nav-icon-img" />
                </span>
                <span className="dona-nav-text">Solicitud de unidades</span>
              </button>
            </li>
          )}

          {/* Solicitudes entrantes — Médico y Admin institución */}
          {verModulosMedico && (
            <li className="dona-nav-item">
              <button
                type="button"
                className={`dona-nav-link ${moduloActivo === 'entrantes' ? 'active' : ''}`}
                onClick={() => handleNavClick('entrantes')}
              >
                <span className="dona-nav-icon">
                  <img src="/assets/iconos_sidenavbar/bandeja-de-entrada.png" alt="Solicitudes entrantes" className="dona-nav-icon-img" />
                </span>
                <span className="dona-nav-text">Solicitudes entrantes</span>
              </button>
            </li>
          )}
        </ul>

        {/* SECCIÓN ADMINISTRACIÓN — Admin institución y Admin general */}
        {verAdministracion && (
          <div className="dona-admin-nav-section">
            <div className="dona-nav-section-title">ADMINISTRACIÓN</div>
            <ul className="dona-nav-list">
              <li className="dona-nav-item">
                <button
                  type="button"
                  className={`dona-nav-link ${moduloActivo === 'usuarios' ? 'active' : ''}`}
                  onClick={() => handleNavClick('usuarios')}
                >
                  <span className="dona-nav-icon">
                    <img src="/assets/iconos_sidenavbar/usuarios-alt.png" alt="Gestión de usuarios" className="dona-nav-icon-img" />
                  </span>
                  <span className="dona-nav-text">Gestión de usuarios</span>
                </button>
              </li>
              {/* Instituciones: solo el admin general (rol 1) */}
              {esAdminGen && (
                <li className="dona-nav-item">
                  <button
                    type="button"
                    className={`dona-nav-link ${moduloActivo === 'instituciones' ? 'active' : ''}`}
                    onClick={() => handleNavClick('instituciones')}
                  >
                    <span className="dona-nav-icon">
                      <img src="/assets/iconos_registroU/edificio.png" alt="Instituciones" className="dona-nav-icon-img" />
                    </span>
                    <span className="dona-nav-text">Instituciones</span>
                  </button>
                </li>
              )}
            </ul>
          </div>
        )}
      </div>

      {/* CERRAR SESIÓN AL PIE DEL SIDEBAR */}
      <div className="dona-sidebar-bottom">
        <button type="button" className="dona-btn-logout" onClick={onLogout}>
          <span className="dona-logout-icon">
            <img src="/assets/iconos_sidenavbar/salida.png" alt="Cerrar sesión" className="dona-nav-icon-img" />
          </span>
          <span>Cerrar sesión</span>
        </button>
      </div>
    </aside>
  );
}

