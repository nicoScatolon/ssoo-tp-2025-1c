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
	"time"
	"sync"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
)

type Handshake struct {
	Identificador string `json:"identificador"`
	IP            string `json:"ip"`
	Puerto        int    `json:"puerto"`
}

type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

type Instruccion struct {
	Tipo        string `json:"tipo"`                     //Tipo de instrucción: NOOP, READ, WRITE, GOTO, IO, INIT_PROC, DUMP_MEMORY, EXIT
	NombreArch  string `json:"nombre_archivo,omitempty"` //Nombre del archivo De instrucciones
	Direccion   int    `json:"direccion,omitempty"`      // para READ, WRITE
	Tamaño      int    `json:"tamaño,omitempty"`         // para INIT_PROC y READ
	Valor       string `json:"valor,omitempty"`          // para GOTO
	Dispositivo string `json:"dispositivo,omitempty"`    // para IO
	TiempoIO    int    `json:"tiempo_io,omitempty"`      // para IO
}


var tlb []EntradaTLB
var cache []EntradaCache
var tlbMu sync.Mutex
var cacheMu sync.Mutex
var punteroClock int

type EntradaTLB struct {
	PID       int
	Pagina    int
	Marco     int
	Timestamp time.Time
}

type EntradaCache struct {
	PID        int
	Pagina     int
	Contenido  string
	Modificado bool
	Referencia bool
}

type PeticionMarco struct {
	PID     int   `json:"pid"`
	Indices []int `json:"indices"`
}

var canalesContinuar = make(map[int]chan string) // PID → canal (con motivo)
var canalesMu sync.Mutex

var interrupciones = make(map[int]chan struct{})
var interrupcionesMu sync.Mutex


// Inicialización y Configuración
func LevantarServidorHTTP(puerto int, mux *http.ServeMux) {
	go func() {
		Logger.Debug("CPU escuchando en el puerto", "puerto", puerto)
		if err := http.ListenAndServe(":"+strconv.Itoa(puerto), mux); err != nil {
			Logger.Error("Error al iniciar servidor HTTP:", "error", err.Error())
		}
	}()
}

func IniciarConfiguracionCPU(identificadorCPU string) {
	globals.ConfigCPU = &globals.Config{}

	configFile, err := os.Open("./configsCPU/config.json")
	ConfigurarLogger(identificadorCPU)
	if err != nil {
		Logger.Error("Error al abrir el archivo de configuración", "error", err)
		panic(err)
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(globals.ConfigCPU); err != nil {
		Logger.Error("Error al decodificar el archivo de configuración", "error", err)
		panic(err)
	}

	globals.IdCPU = identificadorCPU
}

// Handshake inicial
func RealizarHandshake(identificador string) {
	handshake := Handshake{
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

func EnviarHandshake(ip string, puerto int, handshake Handshake) error {
	body, err := json.Marshal(handshake)
	if err != nil {
		Logger.Error("error codificando handshake:", "error", err.Error())
		return err
	}

	url := fmt.Sprintf("http://%s:%d/handshake", ip, puerto)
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

func ConfigurarLogger(identificador string) {
	nombreArchivo := fmt.Sprintf("logs/cpu_%s.log", identificador)

	err := os.MkdirAll("logs", os.ModePerm)
	if err != nil {
		Logger.Error("No se pudo crear carpeta de logs", "error", err)
		panic(err)
	}

	logFile, err := os.OpenFile(nombreArchivo, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		Logger.Error("No se pudo abrir el archivo de log", "archivo", nombreArchivo, "error", err)
		panic(err)
	}

	logLevel := slog.LevelInfo
	switch globals.ConfigCPU.LogLevel {
	case "DEBUG":
		logLevel = slog.LevelDebug
	case "INFO":
		logLevel = slog.LevelInfo
	case "WARN":
		logLevel = slog.LevelWarn
	case "ERROR":
		logLevel = slog.LevelError
	}

	handler := slog.NewTextHandler(io.MultiWriter(os.Stdout, logFile), &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: false,
	})

	Logger = slog.New(handler)
	Logger.Info("Logger iniciado correctamente", "cpu_id", identificador)
}

// ======================
// Handlers
func HandleDispatch(w http.ResponseWriter, r *http.Request) {
	var ctx ContextoEjecucion
	err := json.NewDecoder(r.Body).Decode(&ctx)
	if err != nil {
		http.Error(w, "Error al recibir contexto", http.StatusBadRequest)
		return
	}
	Logger.Debug("Recibido proceso", "pid", ctx.PID, "pc", ctx.PC)

	go EjecutarProceso(ctx)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func HandleInterrupt(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID int `json:"pid"`
	}

	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "Error decodificando interrupción", http.StatusBadRequest)
		return
	}

	interrupcionesMu.Lock()
	canal, existe := interrupciones[datos.PID]
	if !existe {
		canal = make(chan struct{}, 1)
		interrupciones[datos.PID] = canal
	}
	// enviar interrupción
	select {
	case canal <- struct{}{}:
		Logger.Debug("Señal de interrupción enviada", "pid", datos.PID)
	default:
		// Si ya había una interrupción pendiente, no hacemos nada
	}
	interrupcionesMu.Unlock()

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Interrupción recibida"))
}

func HandleContinuar(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID int `json:"pid"`
		Motivo string `json:"motivo"`
	}

	if err := json.NewDecoder(r.Body).Decode(&datos); err != nil {
		http.Error(w, "Error decodificando JSON", http.StatusBadRequest)
		return
	}

	Logger.Debug("Recibido CONTINUAR", "pid", datos.PID, "motivo", datos.Motivo)

	canalesMu.Lock()
	canal, existe := canalesContinuar[datos.PID]
	canalesMu.Unlock()

	if existe {
		canal <- datos.Motivo // desbloquear canal
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	} else {
		Logger.Warn("No existe canal de espera para PID", "pid", datos.PID)
		http.Error(w, "PID no esperando", http.StatusNotFound)
	}
}

// Ciclo de Instrucción
func EjecutarProceso(ctx ContextoEjecucion) {
	for {
		instr, err := ObtenerInstruccion(ctx)
		if err != nil {
			Logger.Error("Error al obtener instrucción", "error", err)
			panic(err)
		}
		EjecutarInstruccion(instr, &ctx)

		if VerificarInterrupcion(ctx.PID) {
			Logger.Debug("Proceso interrumpido", "pid", ctx.PID)
			NotificarInterruptAlKernel(ctx.PID, ctx.PC, "Replanificacion")
			return
		}
	}
}

// Fetch
func ObtenerInstruccion(ctx ContextoEjecucion) (*Instruccion, error) {
	url := fmt.Sprintf("http://%s:%d/pedir-instruccion", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{"pid": ctx.PID, "pc": ctx.PC})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var instr Instruccion
	json.NewDecoder(resp.Body).Decode(&instr)
	Logger.Info(fmt.Sprintf("## PID: %d - FETCH - Program Counter: %d", ctx.PID, ctx.PC))
	Logger.Info(fmt.Sprintf("## PID: %d - Ejecutando: %s - %v", ctx.PID, instr.Tipo, instr))
	return &instr, nil
}

// Execute
func EjecutarInstruccion(instr *Instruccion, ctx *ContextoEjecucion) {
	switch DecodificarInstruccion(instr) {

	case "noop":
		time.Sleep(100 * time.Millisecond)
		ctx.PC++

	case "requiere_traduccion":
		marco, offset, pagina, err := TraducirDireccion(ctx.PID, instr.Direccion) //pasa el pid y la DL
		if err != nil {
			Logger.Error("Error en traducción MMU", "error", err)
			return
		}

		var contenido string
		if instr.Tipo == "READ" {
			if globals.ConfigCPU.CacheEntries > 0 {
				if val, hit := BuscarEnCache(ctx.PID, pagina); hit {
					contenido = val
				} else {
					contenido, err := LeerMemoria(ctx.PID, marco, offset) //lee un byte de memoria
					if err != nil {
						Logger.Error("Error leyendo memoria", "error", err)
						return
					}
					AgregarACache(ctx.PID, pagina, contenido, false)
				}
			} else {
				contenido, err = LeerMemoria(ctx.PID, marco, offset)
				if err != nil {
					Logger.Error("Error leyendo memoria", "error", err)
					return
				}
			}

			Logger.Info(fmt.Sprintf("PID: %d - Acción: LEER - Dirección Física: %d %d - Valor: %s", ctx.PID, marco, offset, contenido))
			fmt.Printf("PID %d: Resultado de READ: %s\n", ctx.PID, contenido)
			ctx.PC++

		} else if instr.Tipo == "WRITE" {
			if globals.ConfigCPU.CacheEntries > 0 {
				AgregarACache(ctx.PID, pagina, instr.Valor, true)
			} else {
				EscribirEnMemoria(ctx.PID, marco, offset, instr.Valor)
			}

			Logger.Info(fmt.Sprintf("PID: %d - Acción: ESCRIBIR - Dirección Física: %d %d - Valor: %s", ctx.PID, marco, offset, instr.Valor))
			ctx.PC++
		}

	case "salto":
		ctx.PC = instr.Direccion

	case "syscall":
		LimpiarTLBPorPID(ctx.PID)
		LimpiarCachePorPID(ctx.PID)
		EnviarSyscallAlKernelYEsperar(*ctx, instr)

		Logger.Debug("Syscall ejecutada, proceso detenido", "pid", ctx.PID)
		return
	case "invalida":
		Logger.Warn("Instrucción desconocida", "tipo", instr.Tipo)
	}
}

// Decode
func DecodificarInstruccion(instr *Instruccion) string {
	switch instr.Tipo {
	case "NOOP":
		return "noop"
	case "READ", "WRITE":
		return "requiere_traduccion"
	case "GOTO":
		return "salto"
	case "IO", "INIT_PROC", "DUMP_MEMORY", "EXIT":
		return "syscall"
	default:
		return "invalida"
	}
}

// CheckInterrupt


func VerificarInterrupcion(pid int) bool {
	interrupcionesMu.Lock()
	canal, ok := interrupciones[pid]
	interrupcionesMu.Unlock()

	if !ok {
		return false
	}

	select {
	case <-canal:
		Logger.Debug("Interrupción recibida", "pid", pid)
		return true
	default:
		return false
	}
}

// funcion a borrar
// func EnviarInterrupcionAlKernel(ctx ContextoEjecucion) {
// 	url := fmt.Sprintf("http://%s:%d/interrupt", config.IPKernel, config.PuertoKernel)
// 	body, _ := json.Marshal(map[string]int{
// 		"pid": ctx.PID,
// 		"pc":  ctx.PC,
// 	})
// 	http.Post(url, "application/json", bytes.NewBuffer(body))
// 	Logger.Info("## Llega interrupción al puerto Interrupt")
// }

// Syscall al Kernel

func EnviarSyscallAlKernelYEsperar(ctx ContextoEjecucion, instr *Instruccion) {
	motivoFinal := TraducirMotivoSyscall(instr.Tipo)

	// Registrar canal de espera por PID
	canalesMu.Lock()
	canal := make(chan string)
	canalesContinuar[ctx.PID] = canal
	canalesMu.Unlock()

	// Enviar syscall al Kernel
	body := map[string]interface{}{
		"pid":    ctx.PID,
		"pc":     ctx.PC,
		"motivo": motivoFinal,
		"args":   instr,
	}
	jsonBody, _ := json.Marshal(body)
	resp, err := http.Post(fmt.Sprintf("http://%s:%d/resultado", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel), "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		Logger.Error("Error enviando syscall al Kernel", "error", err)
		return
	}
	resp.Body.Close()

	Logger.Debug("Esperando confirmación de Kernel para continuar", "pid", ctx.PID)

	// Espera bloqueante hasta que el Kernel responda con /continuar
	<-canal

	Logger.Debug("Syscall finalizada", "pid", ctx.PID, "motivo", motivoFinal)

	// Limpiar canal
	canalesMu.Lock()
	delete(canalesContinuar, ctx.PID)
	canalesMu.Unlock()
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

func NotificarInterruptAlKernel(ctx ContextoEjecucion, instr *Instruccion, motivo string) {
	body := map[string]interface{}{
		"pid":    ctx.PID,
		"pc":     ctx.PC,
		"motivo": motivo,
		"args":   instr,
	}
	jsonBody, _ := json.Marshal(body)
	resp, err := http.Post(fmt.Sprintf("http://%s:%d/resultado", globals.ConfigCPU.IPKernel, globals.ConfigCPU.PuertoKernel), "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		Logger.Error("Error notificando al Kernel", "error", err)
		return
	}
	defer resp.Body.Close()

	Logger.Debug("Notificado al Kernel", "pid", ctx.PID, "pc", ctx.PC, "motivo", motivo)
}

// MMU, TLB y Caché
func TraducirDireccion(pid int, direccionLogica int) (int, int, int, error) { //traducir de DL a DF
	tamPagina := globals.ConfigCPU.PageSize
	numeroPagina := direccionLogica / tamPagina
	desplazamiento := direccionLogica % tamPagina

	// Intentar TLB
	tlbMu.Lock()
	for i, entrada := range tlb {
		if entrada.PID == pid && entrada.Pagina == numeroPagina {
			tlb[i].Timestamp = time.Now()
			tlbMu.Unlock()
			Logger.Info(fmt.Sprintf("PID: %d - TLB HIT - Pagina: %d", pid, numeroPagina))
			return entrada.Marco, desplazamiento, numeroPagina, nil
		}
	}
	tlbMu.Unlock()

	// TLB Miss → pedir a Memoria
	indices := CalcularIndices(numeroPagina)
	marco, err := SolicitarMarcoDesdeMemoria(pid, indices)
	if err != nil {
		return -1, desplazamiento, numeroPagina, err
	}

	Logger.Info(fmt.Sprintf("PID: %d - OBTENER MARCO - Pagina: %d - Marco: %d", pid, numeroPagina, marco))
	AgregarATLB(pid, numeroPagina, marco)
	return marco, desplazamiento, numeroPagina, nil
}

func CalcularIndices(pagina int) []int {
	n := globals.ConfigCPU.NumberOfLevels
	e := globals.ConfigCPU.EntriesPerPage
	indices := make([]int, n)
	resto := pagina
	for i := n - 1; i >= 0; i-- {
		pot := 1
		for j := 0; j < n-1-i; j++ {
			pot *= e
		}
		indices[i] = (resto / pot) % e
	}
	return indices
}

func SolicitarMarcoDesdeMemoria(pid int, indices []int) (int, error) {
	url := fmt.Sprintf("http://%s:%d/obtener-marco", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	body := map[string]interface{}{
		"pid":     pid,
		"indices": indices,
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		Logger.Error("Error serializando petición de marco", "pid", pid, "indices", indices, "error", err)
		return 0, fmt.Errorf("error serializando petición de marco: %w", err)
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
		Logger.Error("Respuesta inválida de Memoria: falta campo 'marco'", "respuesta", res)
		return 0, fmt.Errorf("respuesta de Memoria inválida: falta campo 'marco'")
	}

	Logger.Debug("Marco recibido correctamente", "pid", pid, "indices", indices, "marco", marco)
	return marco, nil
}

func AgregarATLB(pid int, pagina int, marco int) {
	tlbMu.Lock()
	defer tlbMu.Unlock()

	if globals.ConfigCPU.TLBEntries == 0 {
		Logger.Debug("TLB deshabilitada, no se agrega entrada")
		return
	}

	nuevaEntrada := EntradaTLB{
		PID:       pid,
		Pagina:    pagina,
		Marco:     marco,
		Timestamp: time.Now(),
	}

	if len(tlb) < globals.ConfigCPU.TLBEntries {
		tlb = append(tlb, nuevaEntrada)
		return
	}

	switch globals.ConfigCPU.TLBReplacement {
	case "LRU":
		idxVieja := 0
		minTime := tlb[0].Timestamp
		for i, e := range tlb {
			if e.Timestamp.Before(minTime) {
				minTime = e.Timestamp
				idxVieja = i
			}
		}
		tlb[idxVieja] = nuevaEntrada
	case "FIFO":
		tlb = append(tlb[1:], nuevaEntrada)
	default:
		Logger.Warn("Algoritmo de reemplazo de TLB desconocido", "algoritmo", globals.ConfigCPU.TLBReplacement)
	}
}

func LimpiarTLBPorPID(pid int) {
	tlbMu.Lock()
	defer tlbMu.Unlock()

	var nuevaTLB []EntradaTLB
	for _, e := range tlb {
		if e.PID != pid {
			nuevaTLB = append(nuevaTLB, e)
		}
	}
	tlb = nuevaTLB
}

func LeerMemoria(pid int, marco int, offset int) (string, error) {
	url := fmt.Sprintf("http://%s:%d/leer-direccion-fisica", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	// Armar el request
	body, _ := json.Marshal(map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
	})

	// Enviar POST
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return "", fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}

	// Estructura con todos los datos esperados
	var result struct {
		PID    int `json:"pid"`
		Marco  int `json:"marco"`
		Offset int `json:"offset"`
		Byte   int `json:"byte"` // Llega como int desde JSON
	}

	// Decodificar
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		Logger.Error("Error decodificando respuesta JSON", "error", err)
		return "", err
	}

	// Validar que la respuesta coincida con lo pedido
	if result.PID != pid || result.Marco != marco || result.Offset != offset {
		Logger.Error("Datos inconsistentes en respuesta de Memoria",
			"esperado_pid", pid, "recibido_pid", result.PID,
			"esperado_marco", marco, "recibido_marco", result.Marco,
			"esperado_offset", offset, "recibido_offset", result.Offset,
		)
		return "", fmt.Errorf("datos de respuesta no coinciden con lo solicitado")
	}

	return string(result.Byte), nil
}

func EscribirEnMemoria(pid int, marco int, offset int, data string) error {
	url := fmt.Sprintf("http://%s:%d/escribir-direccion-fisica", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	numero, err := strconv.Atoi(data)
	if err != nil {
		return fmt.Errorf("error convirtiendo data a int: %w", err)
	}

	body, err := json.Marshal(map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
		"byte":   numero,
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
	Logger.Debug("Escritura en memoria exitosa", "pid", pid, "marco", marco, "offset", offset, "data", data)
	return nil
}

func PedirPaginaCompleta(pid int, marco int, offset int) ([]byte, error) {
	url := fmt.Sprintf("http://%s:%d/leer-pagina-completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	body := map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
	}

	body, _ := json.Marshal(map[string]int{"pid": ctx.PID, "pc": ctx.PC})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}

	return "", nil
}

func EscribirPaginaCompleta(pid int, pagina int, offset int, contenido string) error {

	return nil
}

func BuscarEnCache(pid int, pagina int, offset io.ByteScanner) (string, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	for i := range cache {
		if cache[i].PID == pid && cache[i].Pagina == pagina {
			cache[i].Referencia = true
			Logger.Info(fmt.Sprintf("PID: %d - Cache Hit - Pagina: %d", pid, pagina))
			return cache[i].Contenido, true
		}
	}
	Logger.Info(fmt.Sprintf("PID: %d - Cache Miss - Pagina: %d", pid, pagina))
	return "", false
}

func AgregarACache(pid, pagina int, contenido string, modificado bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	if globals.ConfigCPU.CacheEntries == 0 {
		Logger.Debug("Caché deshabilitada, no se agrega entrada")
		return
	}

	nuevaEntrada := EntradaCache{
		PID:        pid,
		Pagina:     pagina,
		Contenido:  contenido,
		Modificado: modificado,
		Referencia: true,
	}

	if len(cache) < globals.ConfigCPU.CacheEntries {
		cache = append(cache, nuevaEntrada)
		Logger.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pagina))
		return
	}

	for {
		victima := &cache[punteroClock]
		algoritmo := globals.ConfigCPU.CacheReplacement

		condicionClock := algoritmo == "CLOCK" && !victima.Referencia
		condicionClockM := algoritmo == "CLOCK-M" && !victima.Referencia && !victima.Modificado

		if condicionClock || condicionClockM {
			if victima.Modificado {
				df := victima.Pagina * globals.ConfigCPU.PageSize
				EscribirEnMemoria(victima.PID, df, victima.Contenido)
				Logger.Info(fmt.Sprintf("PID: %d - Memory Update - Pagina: %d", victima.PID, victima.Pagina))
			}

			cache[punteroClock] = nuevaEntrada
			Logger.Info(fmt.Sprintf("PID: %d - Cache Replace - Pagina: %d", pid, pagina))
			punteroClock = (punteroClock + 1) % globals.ConfigCPU.CacheEntries
			return
		}

		victima.Referencia = false
		punteroClock = (punteroClock + 1) % globals.ConfigCPU.CacheEntries
	}
}

func LimpiarCachePorPID(pid int) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	var nuevaCache []EntradaCache
	for _, entrada := range cache {
		if entrada.PID != pid {
			nuevaCache = append(nuevaCache, entrada)
			continue
		}
		if entrada.Modificado {
			df := entrada.Pagina * globals.ConfigCPU.PageSize
			EscribirEnMemoria(entrada.PID, df, entrada.Contenido)
			Logger.Info(fmt.Sprintf("PID: %d - Memory Update - Pagina: %d - Frame: %d",
				entrada.PID, entrada.Pagina, entrada.Pagina))
		}
	}
	cache = nuevaCache
}
