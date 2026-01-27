# The Rise of Gopher

🎓 **Trabajo Práctico – Sistemas Operativos**
🏫 *Universidad Tecnológica Nacional – Facultad Regional Buenos Aires (UTN-FRBA)*
📅 *Primer cuatrimestre de 2025*

---

> 💡 Este proyecto propone una simulación didáctica de un sistema operativo moderno, enfocándose en la interacción entre sus componentes internos y en la aplicación práctica de los conceptos vistos en clase.

---

## 👥 Integrantes

- [Mateo Brancato](https://github.com/MateooSB)
- [German Carapezza](https://github.com/GerCarapezza)
- [Franco Ibañez](https://github.com/franmaxi)
- [Dalia Morel](https://github.com/daliamorel24)
- [Nicolás Scatolon](https://github.com/nicoScatolon)

---

## 📘 Links de Interés

[![PDF](https://img.shields.io/badge/Enunciado-PDF-red)](Episodio%20IX%20-%20The%20Rise%20of%20Gopher.pdf)

[![PDF](https://img.shields.io/badge/Pruebas-PDF-blue)](Pruebas%20-%20Episode%20III%20%20Episode%20XI.pdf)

---

## 🧠 Descripción general del proyecto

El sistema implementado replica, de forma modular, el funcionamiento interno de un sistema operativo. Cada componente se ejecuta como un proceso independiente y se comunica con los demás a través de **protocolos de red**, permitiendo una arquitectura distribuida y escalable.

Los módulos principales del sistema son:

* 🧠 **Kernel**: Franco Ibañez y Dalia Morel
* ⚙️ **CPU**: Mateo Brancato, German Carapezza y Nicolás Scatolon
* 💾 **Memoria**: German Carapezza y Nicolás Scatolon
* 🔌 **I/O**: Nicolás Scatolon


El proyecto permite ejecutar procesos definidos por pseudocódigo, administrar su ciclo de vida completo y simular el impacto realista de la memoria virtual y la entrada/salida bloqueante.

---

## 🧩 Componentes del sistema

### 🧠 Kernel

El Kernel actúa como el **orquestador central** del sistema. Sus responsabilidades incluyen:

* Creación, planificación y finalización de procesos.
* Manejo de los estados clásicos: `NEW`, `READY`, `EXEC`, `BLOCKED`, `READY_SUSPENDED`, `BLOCKED_SUSPENDED` y `EXIT`.
* Implementación de planificación de **largo**, **mediano** y **corto plazo**.
* Selección dinámica del algoritmo de corto plazo mediante archivo de configuración:

  * FIFO
  * SJF con y sin desalojo
  * Algoritmo propio definido para el trabajo
* Coordinación con:

  * **CPU**, para el despacho y desalojo de procesos.
  * **Memoria**, para la inicialización, suspensión y liberación de procesos.
  * **I/O**, para la gestión de bloqueos por dispositivos.
* Registro de métricas y generación de logs detallados sobre cambios de estado y decisiones de planificación.

---

### ⚙️ CPU

La CPU simula la ejecución de instrucciones de los procesos mediante el clásico **ciclo de instrucción**:

`Fetch → Decode → Execute`

Principales características:

* Comunicación con el Kernel mediante dos canales independientes:

  * **Dispatch**, para recibir contextos de ejecución.
  * **Interrupt**, para recibir señales de desalojo.
* Acceso a Memoria para obtener instrucciones y datos.
* Traducción de direcciones lógicas a físicas a través de una **MMU**, con soporte de **TLB**.
* Implementación de algoritmos de reemplazo configurables para la TLB.
* Ejecución de instrucciones de pseudocódigo como operaciones de lectura, escritura, saltos, llamadas a I/O y finalización del proceso.

---

### 💾 Memoria

Este módulo representa la **memoria principal** del sistema junto con un área de **swap** persistente.

Funcionalidades:

* Administración del espacio de direcciones de cada proceso mediante **paginación**.
* Manejo de tablas de páginas y asignación de marcos físicos.
* Atención de solicitudes provenientes de:

  * Kernel (alta, suspensión y baja de procesos).
  * CPU (lectura de instrucciones y acceso a datos).
* Simulación de operaciones de **swap in** y **swap out**, incluyendo retardos configurables para modelar el acceso a disco.
* Registro de métricas y posibilidad de generar dumps del estado de la memoria.

---

### 🔌 I/O

Cada módulo de I/O representa un **dispositivo independiente** capaz de ejecutar operaciones bloqueantes.

* Recibe solicitudes desde el Kernel indicando:

  * Proceso solicitante.
  * Tiempo de operación a simular.
* Bloquea el proceso durante el tiempo indicado.
* Notifica al Kernel una vez finalizada la operación para su replanificación.
* Se pueden ejecutar concurrentemente múltiples instancias de I/O.

---
