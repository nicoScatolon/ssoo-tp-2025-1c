package utils

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/sisoputnfrba/tp-golang/cpu/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

type ContextoEjecucion struct {
	PID int `json:"pid"`
	PC  int `json:"pc"`
}

type Instruccion struct {
	Tipo        string `json:"tipo"`
	Direccion   int    `json:"direccion,omitempty"`
	Tamaño      int    `json:"tamaño,omitempty"`
	Valor       string `json:"valor,omitempty"`
	Dispositivo string `json:"dispositivo,omitempty"`
	TiempoIO    int    `json:"tiempo_io,omitempty"`
}

var config *globals.Config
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

func IniciarConfiguracionCPU() {
	globals.ConfigCPU = &globals.Config{}
	config = globals.ConfigCPU

	err := connectionUtils.IniciarConfiguracion("./configsCPU/config.json", config)
	if err != nil {
		Logger.Error("Error al cargar la configuración", "error", err)
		panic(err)
	}
}

func RealizarHandshake(identificador string) {
	handshake := connectionUtils.Handshake{
		Identificador: identificador,
		IP:            config.IPCpu,
		Puerto:        config.PuertoCPU,
	}

	Logger.Debug("Enviando handshake al Kernel...")
	if err := connectionUtils.EnviarHandshake(config.IPKernel, config.PuertoKernel, handshake); err != nil {
		Logger.Error("Error enviando handshake al Kernel", "error", err)
		panic(err)
	}
}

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
			NotificarRetornoAlKernel(ctx.PID, ctx.PC, "INTERRUPCION")
			return
		}
	}
}

// Fetch
func ObtenerInstruccion(ctx ContextoEjecucion) (*Instruccion, error) {
	url := fmt.Sprintf("http://%s:%d/get-instruction", config.IPMemoria, config.PuertoMemoria)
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
		dirFisica, pagina, err := TraducirDireccion(ctx.PID, instr.Direccion)
		if err != nil {
			Logger.Error("Error en traducción MMU", "error", err)
			return
		}

		if instr.Tipo == "READ" {
			var contenido string
			if config.CacheEntries > 0 {
				if val, hit := BuscarEnCache(ctx.PID, pagina); hit {
					contenido = val
				} else {
					contenido = LeerMemoria(ctx.PID, dirFisica, instr.Tamaño)
					AgregarACache(ctx.PID, pagina, contenido, false)
				}
			} else {
				contenido = LeerMemoria(ctx.PID, dirFisica, instr.Tamaño)
			}

			Logger.Info(fmt.Sprintf("PID: %d - Acción: LEER - Dirección Física: %d - Valor: %s", ctx.PID, dirFisica, contenido))
			fmt.Printf("PID %d: Resultado de READ: %s\n", ctx.PID, contenido)
			ctx.PC++

		} else if instr.Tipo == "WRITE" {
			if config.CacheEntries > 0 {
				AgregarACache(ctx.PID, pagina, instr.Valor, true)
			} else {
				EscribirEnMemoria(ctx.PID, dirFisica, instr.Valor)
			}

			Logger.Info(fmt.Sprintf("PID: %d - Acción: ESCRIBIR - Dirección Física: %d - Valor: %s", ctx.PID, dirFisica, instr.Valor))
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
var interrupciones = make(map[int]chan struct{})
var interrupcionesMu sync.Mutex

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

func TraducirDireccion(pid int, dirLogica int) (int, int, error) {
	tamPagina := 64 //REVISAR, ESTA HARDCODEADO. Memoria tiene estos datos
	cantEntradas := 4
	niveles := 2

	nroPagina := dirLogica / tamPagina
	desplazamiento := dirLogica % tamPagina

	tlbMu.Lock()
	for i, entrada := range tlb {
		if entrada.PID == pid && entrada.Pagina == nroPagina {
			tlb[i].Timestamp = time.Now()
			tlbMu.Unlock()
			Logger.Info(fmt.Sprintf("PID: %d - TLB HIT - Pagina: %d", pid, nroPagina))
			return entrada.Marco*tamPagina + desplazamiento, nroPagina, nil
		}
	}
	tlbMu.Unlock()
	Logger.Info(fmt.Sprintf("PID: %d - TLB MISS - Pagina: %d", pid, nroPagina))

	// Simulación de consulta de marco
	marco, err := SolicitarMarcoAMemoria(pid, nroPagina, niveles, cantEntradas)
	if err != nil {
		return 0, nroPagina, err
	}
	Logger.Info(fmt.Sprintf("PID: %d - OBTENER MARCO - Página: %d - Marco: %d", pid, nroPagina, marco))

	AgregarATLB(pid, nroPagina, marco)
	return marco*tamPagina + desplazamiento, nroPagina, nil
}

func SolicitarMarcoAMemoria(pid, pagina, niveles, entradas int) (int, error) {
	url := fmt.Sprintf("http://%s:%d/get-frame", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{
		"pid":      pid,
		"pagina":   pagina,
		"niveles":  niveles,
		"entradas": entradas,
	})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	var data map[string]int
	err = json.NewDecoder(resp.Body).Decode(&data)
	if err != nil {
		return 0, err
	}
	return data["marco"], nil
}

func AgregarATLB(pid, pagina, marco int) {
	tlbMu.Lock()
	defer tlbMu.Unlock()

	entrada := EntradaTLB{PID: pid, Pagina: pagina, Marco: marco, Timestamp: time.Now()}
	if len(tlb) < config.TLBEntries {
		tlb = append(tlb, entrada)
		return
	}

	indice := 0
	if config.TLBReplacement == "LRU" {
		menor := time.Now()
		for i, e := range tlb {
			if e.Timestamp.Before(menor) {
				indice = i
				menor = e.Timestamp
			}
		}
	}
	tlb[indice] = entrada
}

func LimpiarTLBPorPID(pid int) {
	tlbMu.Lock()
	defer tlbMu.Unlock()
	nuevaTLB := []EntradaTLB{}
	for _, e := range tlb {
		if e.PID != pid {
			nuevaTLB = append(nuevaTLB, e)
		}
	}
	tlb = nuevaTLB
}

func LeerMemoria(pid, dirFisica, tam int) string {
	url := fmt.Sprintf("http://%s:%d/read", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"size": tam,
	})
	resp, _ := http.Post(url, "application/json", bytes.NewBuffer(body))
	defer resp.Body.Close()

	var result map[string]string
	json.NewDecoder(resp.Body).Decode(&result)
	return result["data"]
}

func EscribirEnMemoria(pid, dirFisica int, data string) {
	url := fmt.Sprintf("http://%s:%d/write", config.IPMemoria, config.PuertoMemoria)
	body, _ := json.Marshal(map[string]interface{}{
		"pid":  pid,
		"dir":  dirFisica,
		"data": data,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
}

var canalesContinuar = make(map[int]chan string) // PID → canal (con motivo)
var canalesMu sync.Mutex

func EnviarSyscallAlKernelYEsperar(ctx ContextoEjecucion, instr *Instruccion) {
	// Registrar canal de espera por PID
	canalesMu.Lock()
	canal := make(chan string)
	canalesContinuar[ctx.PID] = canal
	canalesMu.Unlock()

	// Enviar syscall al Kernel
	body := map[string]interface{}{
		"pid":         ctx.PID,
		"pc":          ctx.PC,
		"instruccion": instr.Tipo,
		"args":        instr,
		"cpu_id":      globals.IdCPU,
	}
	jsonBody, _ := json.Marshal(body)
	resp, err := http.Post(fmt.Sprintf("http://%s:%d/syscall", config.IPKernel, config.PuertoKernel), "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		Logger.Error("Error enviando syscall al Kernel", "error", err)
		return
	}
	resp.Body.Close()

	Logger.Debug("Esperando confirmación de Kernel para continuar", "pid", ctx.PID)

	// Espera bloqueante hasta que el Kernel responda con /continuar
	motivo := <-canal

	Logger.Debug("Syscall finalizada", "pid", ctx.PID, "motivo", motivo)

	// Luego notifica al Kernel el retorno
	NotificarRetornoAlKernel(ctx.PID, ctx.PC, motivo)

	// Limpiar canal
	canalesMu.Lock()
	delete(canalesContinuar, ctx.PID)
	canalesMu.Unlock()
}

func HandleContinuar(w http.ResponseWriter, r *http.Request) {
	var datos struct {
		PID    int    `json:"pid"`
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

func NotificarRetornoAlKernel(pid, pc int, motivo string) {
	body := map[string]interface{}{
		"pid":    pid,
		"pc":     pc,
		"motivo": motivo,
		"cpu_id": globals.IdCPU,
	}
	jsonBody, _ := json.Marshal(body)
	resp, err := http.Post(fmt.Sprintf("http://%s:%d/retorno", config.IPKernel, config.PuertoKernel), "application/json", bytes.NewBuffer(jsonBody))
	if err != nil {
		Logger.Error("Error notificando retorno al Kernel", "error", err)
		return
	}
	defer resp.Body.Close()

	Logger.Debug("Notificado retorno al Kernel", "pid", pid, "pc", pc, "motivo", motivo)
}

func EnviarInterrupcionAlKernel(ctx ContextoEjecucion) {
	url := fmt.Sprintf("http://%s:%d/interrupt", config.IPKernel, config.PuertoKernel)
	body, _ := json.Marshal(map[string]int{
		"pid": ctx.PID,
		"pc":  ctx.PC,
	})
	http.Post(url, "application/json", bytes.NewBuffer(body))
	Logger.Info("## Llega interrupción al puerto Interrupt")
}

func BuscarEnCache(pid, pagina int) (string, bool) {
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

	entrada := EntradaCache{
		PID:        pid,
		Pagina:     pagina,
		Contenido:  contenido,
		Modificado: modificado,
		Referencia: true,
	}

	if len(cache) < config.CacheEntries {
		cache = append(cache, entrada)
		Logger.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pagina))
		return
	}

	for {
		v := &cache[punteroClock]
		if config.CacheReplacement == "CLOCK" {
			if !v.Referencia {
				cache[punteroClock] = entrada
				Logger.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pagina))
				punteroClock = (punteroClock + 1) % config.CacheEntries
				return
			}
			v.Referencia = false
		} else if config.CacheReplacement == "CLOCK-M" {
			if !v.Referencia && !v.Modificado {
				cache[punteroClock] = entrada
				Logger.Info(fmt.Sprintf("PID: %d - Cache Add - Pagina: %d", pid, pagina))
				punteroClock = (punteroClock + 1) % config.CacheEntries
				return
			}
			v.Referencia = false
		}

		punteroClock = (punteroClock + 1) % config.CacheEntries
	}
}

func LimpiarCachePorPID(pid int) {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	var nuevaCache []EntradaCache
	for _, e := range cache {
		if e.PID != pid {
			nuevaCache = append(nuevaCache, e)
		} else if e.Modificado {
			// Simula actualización en Memoria
			// Logger.Info(fmt.Sprintf("PID: %d - Memory Update - Página: %d - Frame: %d", e.PID, e.Pagina, frame))
		}
	}
	cache = nuevaCache
}

// ---------------CONFIGURACIONES---------------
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
