package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/utils/colorLogs"
)

// Inicializacion y Configuracion
func LevantarServidorHTTP(puerto int, mux *http.ServeMux) {

	Logger.Debug("CPU escuchando en el puerto", "puerto", puerto)
	if err := http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
		Logger.Error("Error al iniciar servidor HTTP:", "error", err.Error())
	}
}

func IniciarConfiguracionCPU(identificadorCPU string, nombreConfig string) {
	globals.ConfigCPU = &globals.Config{}

	path := fmt.Sprintf("./config/%s-config-%s.json", identificadorCPU, nombreConfig)
	configFile, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Printf("Archivo de configuracion no encontrado: %s\n", path)
		} else {
			fmt.Printf("Error al abrir archivo de configuracion: %v\n", err)
		}
		panic(err)
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(globals.ConfigCPU); err != nil {
		fmt.Println("Error al parsear config:", err)
		panic(err)
	}

	ConfigurarLogger(identificadorCPU)

	ObtenerInfoDesdeMemoria()
}

func ObtenerInfoDesdeMemoria() {
	url := fmt.Sprintf("http://%s:%d/obtener-datos-memoria", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	resp, err := http.Get(url)
	if err != nil {
		Logger.Error("Error al conectarse con Memoria", "error", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error("Respuesta no exitosa desde Memoria", "status", resp.StatusCode)
		return
	}

	var info globals.InfoMemoria
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		Logger.Error("Error al decodificar datos de Memoria", "error", err)
		return
	}

	Logger.Debug("Datos obtenidos desde Memoria", "info", info)

	globals.ConfigCPU.PageSize = info.PageSize
	globals.ConfigCPU.EntriesPerPage = info.EntradasPorPagina
	globals.ConfigCPU.NumberOfLevels = info.NumeroDeNiveles
}

// Handshake inicial
func RealizarHandshake(identificador string) {
	handshake := globals.Handshake{
		Identificador: identificador,
		IP:            globals.ConfigCPU.IPCpu,
		Puerto:        globals.ConfigCPU.PuertoCPU,
	}

	Logger.Debug("Enviando handshake al Kernel...")
	if err := EnviarHandshake(globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel, handshake); err != nil {
		Logger.Error("Error enviando handshake al Kernel", "error", err)
		panic(err)
	}
}

func EnviarHandshake(ip string, puerto int, handshake globals.Handshake) error {
	body, err := json.Marshal(handshake)
	if err != nil {
		Logger.Error("error codificando handshake:", "error", err.Error())
		return err
	}

	url := fmt.Sprintf("http://%s:%d/handshake-cpu", ip, puerto)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("error enviando handshake a ip:%s puerto:%d -> %s", "ip", ip, "puerto", puerto, "error", err.Error())
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		Logger.Error("respuesta no exitosa del servidor:", "error", resp.Status)
		return fmt.Errorf("respuesta no exitosa: %s", resp.Status)
	}

	Logger.Debug("respuesta del servidor:", "status", resp.Status)
	return nil
}

// Logger
var Logger *slog.Logger

// Inicializa el logger global con consola coloreada + archivo especifico por CPU
func ConfigurarLogger(identificador string) {
	logLevel := parsearNivel(globals.ConfigCPU.LogLevel)

	// Crear carpeta de logs
	if err := os.MkdirAll("logs", os.ModePerm); err != nil {
		panic(fmt.Errorf("no se pudo crear carpeta de logs: %w", err))
	}

	// Crear archivo logs/cpu_<identificador>.log
	nombreArchivo := fmt.Sprintf("logs/cpu_%s.log", identificador)
	archivo, err := os.OpenFile(nombreArchivo, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		panic(fmt.Errorf("no se pudo abrir archivo de log %s: %w", nombreArchivo, err))
	}

	// Handler para archivo
	handlerArchivo := slog.NewTextHandler(archivo, &slog.HandlerOptions{
		Level: logLevel,
	})

	// Handler para consola con colores
	colorHandler := &colorLogs.ColorHandler{
		Handler: slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: logLevel,
		}),
	}

	// Handler combinado
	handler := &colorLogs.TeeHandler{
		Handlers: []slog.Handler{
			colorHandler,
			handlerArchivo,
		},
	}

	// Crear logger global
	Logger = slog.New(handler)
	Logger.Debug("Logger iniciado correctamente", "cpu_id", identificador)
}

// Mapeo de string a slog.Level
func parsearNivel(n string) slog.Level {
	switch strings.ToUpper(n) {
	case "DEBUG":
		return slog.LevelDebug
	case "INFO":
		return slog.LevelInfo
	case "WARN":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Handlers
func HandleDispatch(w http.ResponseWriter, r *http.Request) {
	var ctx globals.ContextoEjecucion
	err := json.NewDecoder(r.Body).Decode(&ctx)
	if err != nil {
		http.Error(w, "Error al recibir contexto", http.StatusBadRequest)
		return
	}

	Logger.Debug("Recibido proceso", "pid", ctx.PID, "pc", ctx.PC)

	// Leer el PID actual de forma segura
	globals.ContextoActualPIDMutex.RLock()
	procesoActual := globals.ContextoActualPID
	globals.ContextoActualPIDMutex.RUnlock()
	Logger.Debug(fmt.Sprintf("Proceso Actual <%d>", procesoActual))

	go EjecutarProceso(&ctx)
	Logger.Debug(fmt.Sprintf("Entrando con pid <%d>", ctx.PID))

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func HandleInterrupt(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID int `json:"pid"`
	}

	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "Error decodificando interrupcion", http.StatusBadRequest)
		return
	}
	//globals.TERMINADOMutex.Lock()
	globals.TERMINADO.Store(true)
	globals.INTERRUPCION.Store(true)
	//globals.TERMINADOMutex.Unlock()

	Logger.Info("## Llega interrupcion al puerto Interrupt")

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Interrupcion recibida"))
}

func HandleContinuar(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID          int  `json:"pid"`
		FinDeProceso bool `json:"findeproceso"`
	}
	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "Error decodificando JSON", http.StatusBadRequest)
		return
	}
	Logger.Debug("Recibido CONTINUAR", "pid", datos.PID)

	globals.CanalesMutex.Lock()
	canal, existe := globals.CanalesContinuar[datos.PID]
	globals.CanalesMutex.Unlock()

	if existe {
		canal <- datos // desbloquear canal
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	} else {
		Logger.Warn("No existe canal de espera para PID", "pid", datos.PID)
		http.Error(w, "PID no esperando", http.StatusNotFound)
	}
}

// Ciclo de Instruccion
// func EjecutarProceso(ctx *globals.ContextoEjecucion) {
// 	globals.ContextoActualPIDMutex.Lock()
// 	globals.ContextoActualPID = ctx.PID
// 	defer globals.ContextoActualPIDMutex.Unlock()

// 	Logger.Debug(fmt.Sprintf("Proceso Actual <%d>", globals.ContextoActualPID))

// 	//globals.TERMINADOMutex.Lock()
// 	// globals.TERMINADO.
// 	//globals.TERMINADOMutex.Unlock()

// 	//globals.INTERRUPCIONMutex.Lock()
// 	// globals.INTERRUPCION.Store(false)
// 	//globals.INTERRUPCIONMutex.Unlock()

// 	for {
// 		//globals.TERMINADOMutex.Lock()
// 		// Logger.Debug(fmt.Sprintf("Valor de la varible TERMINADO", globals.TERMINADO))
// 		if globals.TERMINADO.CompareAndSwap(true, false) {
// 			// globals.TERMINADO = false
// 			// globals.TERMINADOMutex.Unlock()
// 			Logger.Debug(fmt.Sprintf("PID <%d> finalizando", ctx.PID))
// 			return
// 		}
// 		//globals.TERMINADOMutex.Unlock()

// 		Logger.Debug("Antes de obtener instruccion")

// 		instr, err := ObtenerInstruccion(*ctx)
// 		if err != nil {
// 			Logger.Error("Error al obtener instruccion", "error", err)
// 			panic(err)
// 		}
// 		// if instr[0] == "IO" {
// 		// 	globals.TERMINADO = true
// 		// 	VerificarInterrupcion(instr, ctx)

// 		// }
// 		// CheckInterrupt
// 		// globals.INTERRUPCIONMutex.Lock()
// 		// interrupcion := globals.INTERRUPCION
// 		// globals.INTERRUPCIONMutex.Unlock()

// 		if globals.INTERRUPCION.CompareAndSwap(true, false) {
// 			globals.TERMINADO.Store(true)
// 			GuardarPaginasDeCacheEnMemoria(ctx.PID)
// 			LimpiarTLB()
// 			LimpiarCache()
// 			Logger.Debug("Proceso interrumpido", "pid", ctx.PID)
// 			NotificarInterruptAlKernel(*ctx, instr, "Replanificacion")
// 			return
// 		}

// 		EjecutarInstruccion(instr, ctx)

// 		//go VerificarInterrupcion(instr, ctx)

//		}
//	}
func EjecutarProceso(ctx *globals.ContextoEjecucion) {
	globals.ContextoActualPIDMutex.Lock()
	globals.ContextoActualPID = ctx.PID
	defer globals.ContextoActualPIDMutex.Unlock()

	Logger.Debug(fmt.Sprintf("Proceso Actual <%d>", globals.ContextoActualPID))

	//globals.TERMINADOMutex.Lock()
	// globals.TERMINADO.
	//globals.TERMINADOMutex.Unlock()

	//globals.INTERRUPCIONMutex.Lock()
	// globals.INTERRUPCION.Store(false)
	//globals.INTERRUPCIONMutex.Unlock()
	globals.TERMINADO.Store(false)
	globals.INTERRUPCION.Store(false)
	for {
		// Revisión de flags antes de avanzar con la instrucción
		if globals.TERMINADO.Load() {
			Logger.Debug(fmt.Sprintf("PID <%d> finalizando", ctx.PID))

			return
		}

		Logger.Debug("Antes de obtener instruccion")

		instr, err := ObtenerInstruccion(*ctx)
		if err != nil {
			Logger.Error("Error al obtener instruccion", "error", err)
			panic(err)
		}

		EjecutarInstruccion(instr, ctx)

		if globals.INTERRUPCION.Load() {
			globals.TERMINADO.Store(true)
			NotificarInterruptAlKernel(*ctx, instr, "Replanificacion")
			GuardarPaginasDeCacheEnMemoria(ctx.PID)
			LimpiarTLB()
			LimpiarCache()
			Logger.Debug("Proceso interrumpido (post-instrucción)", "pid", ctx.PID)
			return
		}
	}
}

// func VerificarInterrupcion(instr []string, ctx *globals.ContextoEjecucion) {
// 	Logger.Debug("Soy antes")

// 	<-globals.Interrupcion
// 	Logger.Debug("Soy despues")
// 	GuardarPaginasDeCacheEnMemoria(ctx.PID)
// 	LimpiarTLB()
// 	LimpiarCache()
// 	NotificarInterruptAlKernel(*ctx, instr, "Replanificacion")
// }

// Fetch
func ObtenerInstruccion(ctx globals.ContextoEjecucion) ([]string, error) {
	url := fmt.Sprintf("http://%s:%d/pedir-instruccion", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{
		"pid":            ctx.PID,
		"nroInstruccion": ctx.PC,
	})

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var respuesta struct {
		Instruccion string `json:"instruccion"`
	}
	json.NewDecoder(resp.Body).Decode(&respuesta)
	Logger.Info(fmt.Sprintf("## PID: <%d> - FETCH - Program Counter: <%d>", ctx.PID, ctx.PC))
	Logger.Debug("Instruccion obtenida", "instruccion", respuesta)

	return strings.Fields(respuesta.Instruccion), nil
}

// Execute
func EjecutarInstruccion(instr []string, ctx *globals.ContextoEjecucion) {

	if len(instr) == 0 {
		Logger.Warn("Instruccion vacia recibida", "pid", ctx.PID, "pc", ctx.PC)
		ctx.PC++
		return
	}

	decode := DecodificarInstruccion(instr[0])

	if len(instr) > 1 {
		Logger.Info(fmt.Sprintf("## PID: <%d> - Ejecutando: <%s> - <%s>", ctx.PID, instr[0], strings.Join(instr[1:], " ")))
	} else {
		Logger.Info(fmt.Sprintf("## PID: <%d> - Ejecutando: <%s>", ctx.PID, instr[0]))
	}

	switch decode {
	case "noop": // NOOP - OCUPA UNICAMENTE UN CICLO DE CPU
		time.Sleep(time.Duration(globals.ConfigCPU.NoopDelay) * time.Millisecond) //dicen q no es necesario el delay
		ctx.PC++

	case "read": // READ - Se lee en cache o en su defecto en memoria por bytes
		tamanio, err := strconv.Atoi(instr[2]) // ejemplo: string: 12 to int => tamanio = 12
		if err != nil {
			Logger.Error("Error al obtener el tamanio del ", "error", err)
			return
		}

		pagina, base, err := BuscarNumeroPaginaYOffset(instr[1])
		Logger.Debug(fmt.Sprintf("## PID: %d - READ - Pagina: %d - Base: %d - Tamanio: %d", ctx.PID, pagina, base, tamanio))
		if err != nil {
			Logger.Error("Error en la obtencion del vector pagina ", "error", err)
			return
		}
		InstruccionREAD(instr, ctx, pagina, base, tamanio)
		ctx.PC++

	case "write": // WRITE - Se escribe en cache o en su defecto en memoria por bytes
		pagina, offset, err := BuscarNumeroPaginaYOffset(instr[1])
		if err != nil {
			Logger.Error("Error en la obtencion del vector pagina ", "error", err)
			return
		}
		InstruccionWRITE(instr, ctx, pagina, offset)
		ctx.PC++

	case "goto": // GOTO - Se debe cambiar el PC a la direccion indicada
		var err error
		ctx.PC, err = strconv.Atoi(instr[1])
		if err != nil {
			Logger.Error("Error al convertir GOTO a entero", "error", err)
			return
		}

	case "syscall-nobloq": // IO y DUMP_MEMORY - Se debe liberar la CPU para que puedan ejecutar
		ctx.PC++
		GuardarPaginasDeCacheEnMemoria(ctx.PID)
		LimpiarCache()
		LimpiarTLB()
		if err := EnviarSyscallNoBloqueante(ctx, instr); err != nil {
			Logger.Error("Error al enviar syscall al Kernel", "error", err)
			return
		}

		Logger.Debug("Syscall ejecutada", "syscall", instr[0], "pid", ctx.PID, "pc", ctx.PC)

	case "syscall-bloq": // INIT_PROC - Se bloquea la CPU hasta que terminen su ejecución
		ctx.PC++
		if err := EnviarSyscallBloqueante(ctx, instr); err != nil {
			Logger.Error("Error al enviar syscall al Kernel", "error", err)
			return
		}

		Logger.Debug("Syscall ejecutada", "syscall", instr[0], "pid", ctx.PID, "pc", ctx.PC)

	case "syscall-exit": // EXIT - Se bloquea la CPU hasta que terminen su ejecución
		LimpiarCache()
		LimpiarTLB()
		if err := EnviarSyscallBloqueante(ctx, instr); err != nil {
			Logger.Error("Error al enviar syscall-exit al Kernel", "error", err)
			return
		}

		Logger.Debug("Syscall ejecutada, proceso detenido", "pid", ctx.PID, "pc", ctx.PC)

	case "invalida": // Si es invalida, Error y se suma el PC
		Logger.Error("Instruccion desconocida", "tipo", instr[0])
		ctx.PC++
		return
	}
}

// Instruccion READ - Leer por bytes
func InstruccionREAD(instr []string, ctx *globals.ContextoEjecucion, pagina int, base int, tamanio int) {
	var marco int
	var contenido []byte
	var offset int

	if base+tamanio > globals.ConfigCPU.PageSize {
		Logger.Error("La base: %d + el tamanio: %d exceden el tamanio de una pagina: %d.")
		return
	}

	if globals.ConfigCPU.CacheEntries > 0 {
		if val, hit := LeerPaginaEnCache(ctx.PID, pagina, base, tamanio); hit {
			contenido = val
		} else {
			marco, offset, err := TraducirDireccion(ctx.PID, pagina, base) //pasa el pid y la DL
			if err != nil {
				Logger.Error("Error en traduccion MMU ", "error", err)
				return
			}

			contenidoPaginaCompleta, err := PedirPaginaCompleta(ctx.PID, marco, 0)
			if err != nil {
				Logger.Error("Error leyendo memoria ", "error", err)
				return
			}

			if offset+tamanio > len(contenidoPaginaCompleta) {
				Logger.Error("Offset + tamaño excede el tamaño de página")
				return
			}

			contenido = contenidoPaginaCompleta[offset : offset+tamanio]

			err = AgregarACache(ctx.PID, pagina, contenido, false, offset)
			if err != nil {
				Logger.Error("Error al agregar a la cache", "error", err)
			}
			// contenido, _ = LeerPaginaEnCache(ctx.PID, pagina, base, tamanio)
		}

	} else {
		var err error
		marco, offset, err = TraducirDireccion(ctx.PID, pagina, base) //pasa el pid y la DL
		if err != nil {
			Logger.Error("Error en traduccion MMU ", "error", err)
			return
		}
		for i := 0; i < tamanio; i++ {
			byteDeContenido, err := LeerMemoria(ctx.PID, marco, offset+i) //lee un byte de memoria
			if err != nil {
				Logger.Error("Error escribiendo en memoria", "offset", base+i, "error", err)
				return
			}
			contenido = append(contenido, byteDeContenido)
		}
	}
	Logger.Info(fmt.Sprintf("PID: <%d> - Accion: <LEER> - Direccion Fisica: <%d%d> - Valor: <%s>", ctx.PID, marco, tamanio, contenido))

	Logger.Debug(fmt.Sprintf("PID %d: Resultado de READ: %s", ctx.PID, string(contenido)))
}

// Instruccion WRITE
func InstruccionWRITE(instr []string, ctx *globals.ContextoEjecucion, pagina int, off int) {
	var marco int
	var offset = off

	if globals.ConfigCPU.CacheEntries > 0 {
		datos := instr[2]
		err := AgregarACache(ctx.PID, pagina, []byte(datos), true, offset)
		if err != nil {
			Logger.Error("Error al agregar a la cache", "error", err)
		}
	} else {
		var err error
		marco, offset, err = TraducirDireccion(ctx.PID, pagina, offset) //pasa el pid y la DL
		if err != nil {
			Logger.Error("Error en traduccion MMU", "error", err)
			return
		}

		for i := 0; i < len(instr[2]); i++ {
			err := EscribirEnMemoria(ctx.PID, marco, offset, instr[2][i])
			if err != nil {
				Logger.Error("Error al escribir en memoria", "offset", offset, "error", err)
				return
			}
			offset++
		}
	}
	Logger.Info(fmt.Sprintf("PID: <%d> - Accion: <ESCRIBIR> - Direccion Fisica: <%d%d> - Valor: <%s>", ctx.PID, marco, offset, instr[2]))
}

// Decode
func DecodificarInstruccion(instr string) string {
	switch instr {
	case "NOOP":
		return "noop"
	case "READ":
		return "read"
	case "WRITE":
		return "write"
	case "GOTO":
		return "goto"
	case "DUMP_MEMORY", "IO":
		return "syscall-nobloq"
	case "INIT_PROC":
		return "syscall-bloq"
	case "EXIT":
		return "syscall-exit"
	default:
		return "invalida"
	}
}

// Esta es para EXIT y INIT_PROC
func EnviarSyscallBloqueante(ctx *globals.ContextoEjecucion, instr []string) error {
	motivoFinal := TraducirMotivoSyscall(instr[0])

	var args1 string
	var args2 int

	switch instr[0] {
	case "INIT_PROC":
		if len(instr) < 3 {
			err := fmt.Errorf("syscall %s requiere 2 argumentos, recibido %d", instr[0], len(instr)-1)
			Logger.Error("Syscall con argumentos insuficientes", "instr", instr, "error", err)
			return err
		}
		args1 = instr[1]
		var err error
		args2, err = strconv.Atoi(instr[2])
		if err != nil {
			Logger.Error("Error al convertir argumento a entero", "instr", instr, "error", err)
			return fmt.Errorf("argumento %s no es un entero válido: %w", instr[2], err)
		}

	case "EXIT":
		args1 = ""
		args2 = 0
	default:
		Logger.Warn("Syscall desconocida", "tipo", instr[0])
		return fmt.Errorf("syscall desconocida: %s", instr[0])
	}

	Logger.Debug(fmt.Sprintf("Argumento 1: %s, Argumento 2: %d", args1, args2))

	// Registrar canal de espera por PID
	globals.CanalesMutex.Lock()
	canal := make(chan globals.Continuar)
	globals.CanalesContinuar[ctx.PID] = canal
	globals.CanalesMutex.Unlock()

	body := map[string]interface{}{
		"pid":     ctx.PID,
		"pc":      ctx.PC,
		"motivo":  motivoFinal,
		"args1":   args1,
		"args2":   args2,
		"syscall": false,
	}

	Logger.Debug(fmt.Sprintf("Enviando Syscall <%s> a Kernel...", instr[0]))
	jsonBody, err := json.Marshal(body)
	if err != nil {
		Logger.Error("Error al serializar JSON para syscall", "error", err)
		return fmt.Errorf("error al serializar JSON de syscall: %w", err)
	}

	resp, err := http.Post(
		fmt.Sprintf("http://%s:%d/resultado-cpu", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel),
		"application/json",
		bytes.NewBuffer(jsonBody),
	)
	if err != nil {
		Logger.Error("Error enviando syscall al Kernel", "error", err)
		return fmt.Errorf("error al enviar syscall al kernel: %w", err)
	}
	defer resp.Body.Close()

	Logger.Debug("Esperando confirmacion de Kernel para continuar", "pid", ctx.PID)

	// Espera bloqueante hasta que el Kernel responda con /continuar
	resultado := <-canal
	Logger.Debug(fmt.Sprintf("Valor esperado de kernel:%v", resultado.FinDeProceso))
	if resultado.FinDeProceso {
		globals.TERMINADO.Store(true)
		//Logger.Debug(fmt.Sprintf("Valor terminado%v: ", globals.TERMINADO))

	}

	Logger.Debug("Syscall finalizada", "pid", ctx.PID, "pc", ctx.PC)

	// Limpiar canal
	globals.CanalesMutex.Lock()
	delete(globals.CanalesContinuar, ctx.PID)
	globals.CanalesMutex.Unlock()

	return nil
}

// Esta es para syscalls IO y DUMP_MEMORY
func EnviarSyscallNoBloqueante(ctx *globals.ContextoEjecucion, instr []string) error {
	motivoFinal := TraducirMotivoSyscall(instr[0])

	var args1 string
	var args2 int

	switch instr[0] {
	case "IO":
		if len(instr) < 3 {
			err := fmt.Errorf("syscall %s requiere 2 argumentos, recibido %d", instr[0], len(instr)-1)
			Logger.Error("Syscall con argumentos insuficientes", "instr", instr, "error", err)
			return err
		}
		args1 = instr[1]
		var err error
		args2, err = strconv.Atoi(instr[2])
		if err != nil {
			Logger.Error("Error al convertir argumento a entero", "instr", instr, "error", err)
			return fmt.Errorf("argumento %s no es un entero válido: %w", instr[2], err)
		}
	case "DUMP_MEMORY":
		args1 = ""
		args2 = 0
	default:
		Logger.Warn("Syscall desconocida", "tipo", instr[0])
		return fmt.Errorf("syscall desconocida: %s", instr[0])
	}

	Logger.Debug(fmt.Sprintf("Argumento 1: %s, Argumento 2: %d", args1, args2))

	body := map[string]interface{}{
		"pid":     ctx.PID,
		"pc":      ctx.PC,
		"motivo":  motivoFinal,
		"args1":   args1,
		"args2":   args2,
		"syscall": true,
	}

	Logger.Debug(fmt.Sprintf("Enviando Syscall <%s> a Kernel...", instr[0]))
	jsonBody, err := json.Marshal(body)
	if err != nil {
		Logger.Error("Error al serializar JSON para syscall", "error", err)
		return fmt.Errorf("error al serializar JSON de syscall: %w", err)
	}

	resp, err := http.Post(
		fmt.Sprintf("http://%s:%d/resultado-cpu", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel),
		"application/json",
		bytes.NewBuffer(jsonBody),
	)
	if err != nil {
		Logger.Error("Error enviando syscall al Kernel", "error", err)
		return fmt.Errorf("error al enviar syscall al kernel: %w", err)
	}
	//globals.TERMINADOMutex.Lock()
	globals.TERMINADO.Store(true)
	//globals.TERMINADOMutex.Unlock()

	defer resp.Body.Close()
	return nil
}

func TraducirMotivoSyscall(tipo string) string {
	switch tipo {
	case "EXIT":
		return "Fin de proceso"
	case "IO":
		return "Interrupcion"
	case "DUMP_MEMORY":
		return "Dump memory"
	case "INIT_PROC":
		return "Iniciar proceso"
	default:
		return "Desconocido"
	}
}

// instr deprecarted
func NotificarInterruptAlKernel(ctx globals.ContextoEjecucion, instr []string, motivo string) {
	body := map[string]interface{}{
		"pid":    ctx.PID,
		"pc":     ctx.PC,
		"motivo": motivo,
		// "args1":   instr[1],
		// "args2":   instr[2],
		"args1":   "",
		"args2":   0,
		"syscall": false,
	}
	jsonBody, _ := json.Marshal(body)
	resp, err := http.Post(fmt.Sprintf("http://%s:%d/resultado-cpu", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel), "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		Logger.Error("Error notificando al Kernel", "error", err)
		return
	}
	defer resp.Body.Close()

	Logger.Debug("Notificado al Kernel", "pid", ctx.PID, "pc", ctx.PC, "motivo", motivo)
}

// MMU, TLB y Cache
func BuscarNumeroPaginaYOffset(dirLogica string) (int, int, error) {
	direccionLogica, err := strconv.Atoi(dirLogica)
	if err != nil {
		fmt.Println("Error al convertir:", err)
		return -1, -1, err
	}

	tamPagina := globals.ConfigCPU.PageSize
	numeroPagina := direccionLogica / tamPagina
	desplazamiento := direccionLogica % tamPagina
	return numeroPagina, desplazamiento, nil
}

// Traduce DL a DF (devuelve: marco, desplazamiento, error)
func TraducirDireccion(pid int, numeroPagina int, desplazamiento int) (int, int, error) {
	// Intentar TLB
	if globals.ConfigCPU.TLBEntries > 0 {
		globals.TLBMutex.Lock()
		if nil != globals.TLB[numeroPagina] {
			globals.TLB[numeroPagina].Timestamp = time.Now()
			globals.TLBMutex.Unlock()
			Logger.Info(fmt.Sprintf("PID: <%d> - TLB HIT - Pagina: <%d>", pid, numeroPagina))
			Logger.Debug(fmt.Sprintf("TLB HIT - Pagina: %d - Marco: %d - Desplazamiento: %d", numeroPagina, globals.TLB[numeroPagina].Marco, desplazamiento))
			return globals.TLB[numeroPagina].Marco, desplazamiento, nil
		}
		globals.TLBMutex.Unlock()

		Logger.Info(fmt.Sprintf("PID: <%d> - TLB MISS - Pagina: <%d>", pid, numeroPagina))

	}

	// TLB Miss - pedir a Memoria
	indices, err := CalcularIndices(numeroPagina)
	if err != nil {
		return -1, desplazamiento, err
	}

	marco, err := SolicitarMarcoDesdeMemoria(pid, indices)
	if err != nil {
		return -1, desplazamiento, err
	}

	Logger.Info(fmt.Sprintf("PID: <%d> - OBTENER MARCO - Pagina: <%d> - Marco: <%d>", pid, numeroPagina, marco))

	if globals.ConfigCPU.TLBEntries > 0 {
		AgregarATLB(pid, numeroPagina, marco)
	}

	return marco, desplazamiento, nil
}

func CalcularIndices(pagina int) ([]int, error) {
	numLevel := globals.ConfigCPU.NumberOfLevels     // Por ejemplo 3
	cantEntradas := globals.ConfigCPU.EntriesPerPage // Por ejemplo 4

	indices := make([]int, numLevel)

	for i := numLevel - 1; i >= 0; i-- {
		indices[i] = pagina % cantEntradas
		pagina /= cantEntradas
	}
	return indices, nil
}

// func potenciaEnterosPos(base int, exp int) int {
// 	result := 1
// 	for i := 0; i < exp; i++ {
// 		result *= base
// 	}
// 	return result
// }

func SolicitarMarcoDesdeMemoria(pid int, indices []int) (int, error) {
	url := fmt.Sprintf("http://%s:%d/obtener-marco", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	body := map[string]interface{}{
		"pid":     pid,
		"indices": indices,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		Logger.Error("Error serializando peticion de marco", "pid", pid, "indices", indices, "error", err)
		return 0, fmt.Errorf("error serializando peticion de marco: %w", err)
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return 0, fmt.Errorf("error enviando POST a Memoria: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return 0, fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}

	var res map[string]int
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		Logger.Error("Error decodificando respuesta de Memoria", "error", err)
		return 0, fmt.Errorf("error decodificando respuesta de Memoria: %w", err)
	}

	marco, ok := res["marco"]
	if !ok {
		Logger.Error("Respuesta invalida de Memoria: falta campo 'marco'", "respuesta", res)
		return 0, fmt.Errorf("respuesta de Memoria invalida: falta campo 'marco'")
	}

	Logger.Debug("Marco recibido correctamente", "pid", pid, "indices", indices, "marco", marco)
	return marco, nil
}

func AgregarATLB(pid int, pagina int, marco int) {
	globals.TLBMutex.Lock()
	defer globals.TLBMutex.Unlock()

	if globals.ConfigCPU.TLBEntries == 0 {
		Logger.Debug("TLB deshabilitada, no se agrega entrada")
		return
	}

	nuevaEntrada := &globals.EntradaTLB{
		Marco:         marco,
		Timestamp:     time.Now(), // para LRU
		TiempoDeCarga: time.Now(), // para FIFO
	}

	if len(globals.TLB) < globals.ConfigCPU.TLBEntries {
		globals.TLB[pagina] = nuevaEntrada
		Logger.Debug(fmt.Sprintf("Agregado a TLB - Pagina: %d - Marco: %d - Puntero: %p", pagina, globals.TLB[pagina].Marco, globals.TLB[pagina]))
		MostrarTLB()
		return
	}

	var paginaAReemplazar int
	switch globals.ConfigCPU.TLBReplacement {
	case "LRU":
		var tiempoMin time.Time
		for pag, entrada := range globals.TLB {
			if tiempoMin.IsZero() || entrada.Timestamp.Before(tiempoMin) {
				tiempoMin = entrada.Timestamp
				paginaAReemplazar = pag
			}
		}
		Logger.Info(fmt.Sprintf("Reemplazando pagina %d por pagina %d", paginaAReemplazar, pagina))
	case "FIFO":
		var tiempoCargaMin time.Time
		for pag, entrada := range globals.TLB {
			if tiempoCargaMin.IsZero() || entrada.TiempoDeCarga.Before(tiempoCargaMin) {
				tiempoCargaMin = entrada.TiempoDeCarga
				paginaAReemplazar = pag
			}
		}
		Logger.Info(fmt.Sprintf("Reemplazando pagina %d por pagina %d", paginaAReemplazar, pagina))
	default:
		Logger.Warn("Algoritmo de reemplazo de TLB desconocido", "algoritmo", globals.ConfigCPU.TLBReplacement)
	}

	globals.TLB[pagina] = nuevaEntrada
	delete(globals.TLB, paginaAReemplazar)
	MostrarTLB()
}

func MostrarTLB() {
	for pag, entrada := range globals.TLB {
		Logger.Debug(fmt.Sprintf("Pagina: %d - Marco: %d ", pag, entrada.Marco))
	}
}

func LimpiarTLB() {
	globals.TLBMutex.Lock()
	globals.TLB = make(map[int]*globals.EntradaTLB)
	globals.TLBMutex.Unlock()
}

func LeerMemoria(pid int, marco int, tamanio int) (byte, error) {
	url := fmt.Sprintf("http://%s:%d/leer-direccion-fisica", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	// Armar el request
	body, _ := json.Marshal(map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": tamanio,
	})

	// Enviar POST
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return 0, fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}

	// Estructura con todos los datos esperados
	var result struct {
		PID     int `json:"pid"`
		Marco   int `json:"marco"`
		Tamanio int `json:"offset"`
		Byte    int `json:"byte"` // Llega como int desde JSON
	}

	// Decodificar
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		Logger.Error("Error decodificando respuesta JSON", "error", err)
		return 0, err
	}

	// Validar que la respuesta coincida con lo pedido
	if result.PID != pid || result.Marco != marco || result.Tamanio != tamanio {
		Logger.Error("Datos inconsistentes en respuesta de Memoria",
			"esperado_pid", pid, "recibido_pid", result.PID,
			"esperado_marco", marco, "recibido_marco", result.Marco,
			"esperado_offset", tamanio, "recibido_offset", result.Tamanio,
		)
		return 0, fmt.Errorf("datos de respuesta no coinciden con lo solicitado")
	}

	Logger.Debug("Lectura de memoria exitosa", "pid", pid, "marco", marco, "offset", tamanio, "byte", string(byte(result.Byte)))
	Logger.Info(fmt.Sprintf("PID: <%d> - Accion: <LEER> - Direccion Fisica: <%d%d> - Valor: <%s>", pid, marco, tamanio, string(byte(result.Byte))))
	return byte(result.Byte), nil
}

func EscribirEnMemoria(pid int, marco int, offset int, data byte) error {
	url := fmt.Sprintf("http://%s:%d/escribir-direccion-fisica", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	body, err := json.Marshal(map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
		"byte":   data,
	})

	if err != nil {
		Logger.Error("Error serializando datos para escribir en memoria", "error", err)
		return err
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return err
	}
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}
	Logger.Debug("Escritura en memoria exitosa", "pid", pid, "marco", marco, "offset", offset, "data", string(data))
	Logger.Info(fmt.Sprintf("PID: <%d> - Accion: <ESCRIBIR> - Direccion Fisica: <%d%d> - Valor: <%s>", pid, marco, offset, string(data)))

	return nil
}

func PedirPaginaCompleta(pid int, marco int, offset int) ([]byte, error) {
	url := fmt.Sprintf("http://%s:%d/leer-pagina-completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	if offset >= 0 && offset < globals.ConfigCPU.PageSize {
		offset = 0
	}

	body, err := json.Marshal(map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
	})
	if err != nil {
		Logger.Error("Error serializando datos para lectura de pagina", "error", err)
		return nil, err
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return nil, fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		Logger.Error("Error leyendo cuerpo de respuesta de Memoria", "error", err)
		return nil, err
	}

	return data, nil
}

func EscribirPaginaCompleta(pid int, marco int, offset int, contenido []byte) error {
	url := fmt.Sprintf("http://%s:%d/escribir-pagina-completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	body, err := json.Marshal(map[string]interface{}{
		"pid":       pid,
		"marco":     marco,
		"offset":    offset,
		"contenido": contenido,
	})
	if err != nil {
		Logger.Error("Error serializando datos para escritura de pagina", "error", err)
		return err
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}

	return nil
}

func LeerPaginaEnCache(pid int, pagina int, base int, offset int) ([]byte, bool) {
	globals.CacheMutex.Lock()
	defer globals.CacheMutex.Unlock()
	//Logger.Debug(fmt.Sprintf("Valor %p: ", globals.Cache[pagina]))

	//Logger.Debug(fmt.Sprintf("Intentando leer cache - Pagina: %d - Contenido actual en cache: %s", pagina, globals.Cache[pagina].Contenido))

	if nil != globals.Cache[pagina] {
		globals.Cache[pagina].Uso = true
		Logger.Info(fmt.Sprintf("PID: <%d> - Cache Hit - Pagina: <%d>", pid, pagina))

		time.Sleep(time.Duration(globals.ConfigCPU.CacheDelay) * time.Millisecond) // Simular latencia de cache
		fragmento := globals.Cache[pagina].Contenido[base : base+offset+1]
		Logger.Debug(fmt.Sprintf("Pagina: %d - Offset: %d - Contenido de la lectura %s", pagina, offset, fragmento))
		return fragmento, true
	} else {
		Logger.Info(fmt.Sprintf("PID: <%d> - Cache Miss - Pagina: <%d>", pid, pagina))
	}
	return nil, false
}

func AgregarACache(pid int, pagina int, contenido []byte, modificado bool, offset int) error { //offset para actualizar pagina
	globals.CacheMutex.Lock()
	defer globals.CacheMutex.Unlock()

	if globals.ConfigCPU.CacheEntries == 0 {
		Logger.Warn("Cache deshabilitada, no se agrega entrada")
		return nil
	}

	if len(contenido) > globals.ConfigCPU.PageSize {
		Logger.Error("Contenido de la pagina excede el tamanio maximo permitido", "tamanio", len(contenido), "maximo", globals.ConfigCPU.PageSize)
		return fmt.Errorf("contenido de la pagina excede el tamanio maximo permitido: %d bytes", globals.ConfigCPU.PageSize)
	}

	if ExisteEnCache(pagina) {
		Logger.Info(fmt.Sprintf("PID: <%d> - Cache Hit - Pagina: <%d>", pid, pagina))
		err := ActualizarPaginaEnCache(pagina, offset, contenido)
		if err != nil {
			Logger.Error("No se pudo actualizar la pagina en cache", "pagina", pagina, "error", err)
		}
		return nil
	}

	nuevaEntrada := &globals.EntradaCache{
		Contenido:  make([]byte, globals.ConfigCPU.PageSize),
		Modificado: modificado,
		Uso:        true,
	}
	paginaVieja := ExisteEnMemoria(pid, pagina, offset)

	if paginaVieja == nil {
		Logger.Debug(fmt.Sprintf("Pagina: %d no esta en cache", pagina))

		copy(nuevaEntrada.Contenido, contenido)

	} else {
		// La página existe en memoria, usar su contenido y aplicar el nuevoContenido desde offset
		copy(nuevaEntrada.Contenido, paginaVieja) // copio lo que ya tiene la memoria

		if offset < 0 || offset+len(contenido) > globals.ConfigCPU.PageSize {
			Logger.Error("Offset o contenido fuera de rango al actualizar desde memoria", "offset", offset, "len", len(contenido))
			return fmt.Errorf("offset inválido o contenido excede el tamaño de página")
		}

		copy(nuevaEntrada.Contenido[offset:], contenido)

		nuevaEntrada.Modificado = modificado
		nuevaEntrada.Uso = true

	}

	Logger.Debug(fmt.Sprintf("Agregando a cache - Pagina: %d - Contenido: %s - Puntero: %p", pagina, contenido, nuevaEntrada))
	if len(globals.Cache) < globals.ConfigCPU.CacheEntries {
		globals.Cache[pagina] = nuevaEntrada
		globals.OrdenCache = append(globals.OrdenCache, pagina)
		Logger.Debug(fmt.Sprintf("Contenido: %s, Pagina%p", globals.Cache[pagina].Contenido, globals.Cache[pagina]))
		//Esta guardado
	} else {
		// Hay que reemplazar una pagina
		switch globals.ConfigCPU.CacheReplacement {
		case "CLOCK":
			err := AlgoritmoClock(pid, pagina, nuevaEntrada)
			if err != nil {
				return err
			}

		case "CLOCK-M":
			err := AlgoritmoClockModificado(pid, pagina, nuevaEntrada)
			if err != nil {
				return err
			}

		default:
			Logger.Warn("Algoritmo de reemplazo de cache desconocido", "algoritmo", globals.ConfigCPU.CacheReplacement)
			return fmt.Errorf("algoritmo de reemplazo de cache desconocido: %s", globals.ConfigCPU.CacheReplacement)
		}
	}

	time.Sleep(time.Duration(globals.ConfigCPU.CacheDelay) * time.Millisecond)

	Logger.Info(fmt.Sprintf("PID: <%d> - Cache Add - Pagina: <%d>", pid, pagina))

	return nil
}

func ExisteEnMemoria(pid int, pagina int, offset int) []byte {
	marco, offset, err := TraducirDireccion(pid, pagina, 0)
	if err != nil {
		Logger.Error("Error traduciendo direccion para agregar a cache", "pagina", pagina, "error", err)
		return nil

	}
	paginaVieja, err := PedirPaginaCompleta(pid, marco, offset)
	if err != nil {
		Logger.Error("Error pidiendo pagina completa para agregar a cache", "pagina", pagina, "error", err)
		return nil
	}

	return paginaVieja

}
func ExisteEnCache(pagina int) bool {
	if globals.Cache[pagina] != nil {
		return true
	} else {
		return false
	}
}

func ActualizarPaginaEnCache(pagina int, offset int, nuevoContenido []byte) error {
	if offset < 0 || offset >= globals.ConfigCPU.PageSize {
		return fmt.Errorf("offset invalido: %d", offset)
	}
	if offset+len(nuevoContenido) > globals.ConfigCPU.PageSize {
		return fmt.Errorf("el contenido + offset excede el tamanio de pagina")
	}

	entrada, existe := globals.Cache[pagina]
	if !existe || entrada == nil {
		return fmt.Errorf("la pagina %d no existe en la cache", pagina)
	}

	for i := 0; i < len(nuevoContenido); i++ {
		entrada.Contenido[offset+i] = nuevoContenido[i]
	}

	globals.Cache[pagina].Modificado = true
	globals.Cache[pagina].Uso = true
	//entrada.Modificado = true
	//entrada.Uso = true

	return nil
}

func AlgoritmoClock(pid int, paginaNueva int, nuevaEntrada *globals.EntradaCache) error {
	for {
		idx := globals.PunteroClock % len(globals.OrdenCache)
		paginaVieja := globals.OrdenCache[idx]
		entrada := globals.Cache[paginaVieja]

		if entrada.Uso {
			entrada.Uso = false
		} else {
			// Si esta modificada hay que escribirla en memoria
			if entrada.Modificado {
				marco, _, err := TraducirDireccion(pid, paginaVieja, 0) // Asegurarse de que la pagina este en memoria
				if err != nil {
					return fmt.Errorf("error traduciendo direccion: %w", err)
				}
				err = EscribirPaginaCompleta(pid, marco, 0, entrada.Contenido)
				if err != nil {
					return fmt.Errorf("error escribiendo pagina modificada a memoria: %w", err)
				}
				Logger.Info(fmt.Sprintf("PID: <%d> - Memory Update - Pagina: <%d> - Frame: <%d>", pid, paginaVieja, marco))
			}
			// Reemplazar la pagina
			ReemplazarPagina(idx, paginaVieja, paginaNueva, nuevaEntrada)

			return nil
		}
		globals.PunteroClock = (idx + 1) % len(globals.OrdenCache)
	}
}

func AlgoritmoClockModificado(pid int, paginaNueva int, nuevaEntrada *globals.EntradaCache) error {
	cantidadEntradas := len(globals.Cache)
	if cantidadEntradas != len(globals.OrdenCache) {
		return fmt.Errorf("cantidad de entradas de cache distinto de orden de cache")
	}

	for {
		puntero := globals.PunteroClock % cantidadEntradas
		ordenCache := globals.OrdenCache
		cache := globals.Cache

		for i := 0; i < globals.ConfigCPU.CacheEntries; i++ {
			numPagina := ordenCache[puntero]

			if !cache[numPagina].Uso && !cache[numPagina].Modificado {
				// Caso 0 0: reemplazar directamente
				ReemplazarPagina(puntero, numPagina, paginaNueva, nuevaEntrada)
				AvanzarPunteroClock(puntero)
				Logger.Debug(fmt.Sprintf("Se encontro una pagina 0 0, reemplazando pagina %d por pagina %d", numPagina, paginaNueva))
				return nil
			}
			puntero = AvanzarPunteroClock(puntero)
		}

		for i := 0; i < globals.ConfigCPU.CacheEntries; i++ {
			numPagina := ordenCache[puntero]
			//Caso 0 1: escribir a memoria y reemplazar
			if !cache[numPagina].Uso && cache[numPagina].Modificado {
				marco, _, err := TraducirDireccion(pid, numPagina, 0) // Asegurarse de que la pagina este en memoria
				if err != nil {
					return fmt.Errorf("error traduciendo direccion: %w", err)
				}
				err = EscribirPaginaCompleta(pid, marco, 0, cache[numPagina].Contenido)
				if err != nil {
					return fmt.Errorf("error escribiendo pagina modificada a memoria: %w", err)
				}
				Logger.Debug(fmt.Sprintf("Se encontro una pagina 0 1, reemplazando pagina %d por pagina %d y cargando en memoria", numPagina, paginaNueva))
				Logger.Info(fmt.Sprintf("PID: <%d> - Memory Update - Pagina: <%d> - Frame: <%d>", pid, numPagina, marco))

				ReemplazarPagina(puntero, numPagina, paginaNueva, nuevaEntrada)
				AvanzarPunteroClock(puntero)

				return nil

			} else {
				// Caso 1 x: solo limpiar uso
				cache[numPagina].Uso = false
				Logger.Debug(fmt.Sprintf("No se encontraron paginas candidatas(1 X), limpiando uso de pagina %d", numPagina))
				puntero = AvanzarPunteroClock(puntero)
			}
		}
	}
}

func AvanzarPunteroClock(puntero int) int {
	globals.PunteroClock = (puntero + 1) % len(globals.OrdenCache)
	return globals.PunteroClock
}

func ReemplazarPagina(idx int, viejaPagina int, nuevaPagina int, nuevaEntrada *globals.EntradaCache) {
	//globals.CacheMutex.Lock()
	delete(globals.Cache, viejaPagina)
	globals.OrdenCache[idx] = nuevaPagina
	globals.Cache[nuevaPagina] = nuevaEntrada
	globals.PunteroClock = (idx + 1) % len(globals.OrdenCache)
	//globals.CacheMutex.Unlock()
	Logger.Info(fmt.Sprintf("Reemplazando pagina %d por pagina %d en cache", viejaPagina, nuevaPagina))
}

func LimpiarCache() {
	globals.CacheMutex.Lock()
	globals.Cache = make(map[int]*globals.EntradaCache)
	globals.CacheMutex.Unlock()

	globals.OrdenCache = []int{}
	globals.PunteroClock = 0
}

func GuardarPaginasDeCacheEnMemoria(pid int) error {
	globals.CacheMutex.Lock()
	defer globals.CacheMutex.Unlock()

	if globals.ConfigCPU.CacheEntries <= 0 {
		return fmt.Errorf("cache deshabilitada, no se guardan paginas")
	}

	for pagina, entrada := range globals.Cache {
		if entrada.Modificado {
			marco, _, err := TraducirDireccion(pid, pagina, 0)
			if err != nil {
				Logger.Error("Error traduciendo direccion al guardar paginas de cache", "error", err)
				return fmt.Errorf("error traduciendo direccion al guardar paginas de cache: %w", err)
			}
			err = EscribirPaginaCompleta(pid, marco, 0, entrada.Contenido)
			if err != nil {
				Logger.Error("Error escribiendo pagina modificada a memoria al guardar paginas de cache", "error", err)
				return fmt.Errorf("error escribiendo pagina modificada a memoria al guardar paginas de cache: %w", err)
			}
			Logger.Info(fmt.Sprintf("PID: <%d< - Memory Update - Pagina: <%d< - Frame: <%d>", pid, pagina, marco))
		}
	}

	return nil
}
