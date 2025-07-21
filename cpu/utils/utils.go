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
	"sync"
	"time"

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

var tlb = make(map[int]*EntradaTLB) // clave: número de página
var cache = make(map[int]*EntradaCache) // clave: número de página
var tlbMu sync.Mutex
var cacheMu sync.Mutex

var ordenCache []int
var punteroClock int

type EntradaTLB struct {
	Marco     int
	Timestamp time.Time //para LRU
	TiempoDeCarga time.Time  // para FIFO
}

type EntradaCache struct {
	Contenido  []byte
	Modificado bool
	Uso bool // Bit de uso para el algoritmo de reemplazo
	// puntero  bool // True si es la ultima posicion del puntero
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
			NotificarInterruptAlKernel(ctx, instr, "Replanificacion")
			return
		}
	}
}

// Fetch
func ObtenerInstruccion(ctx ContextoEjecucion) ([]string, error) {
	url := fmt.Sprintf("http://%s:%d/pedir-instruccion", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)
	body, _ := json.Marshal(map[string]int{
		"pid": ctx.PID, 
		"nroInstruccion": ctx.PC,
	})
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	LimpiarTLB()
	LimpiarCache()
	var instruccion string
	json.NewDecoder(resp.Body).Decode(&instruccion)
	Logger.Info(fmt.Sprintf("## PID: %d - FETCH - Program Counter: %d", ctx.PID, ctx.PC))
	Logger.Debug("Instrucción obtenida", "instruccion", instruccion)

	return strings.Fields(instruccion), nil
}

// Execute
func EjecutarInstruccion(instr []string, ctx *ContextoEjecucion) {
	switch DecodificarInstruccion(instr[0]) {

	case "noop":
		time.Sleep(100 * time.Millisecond)
		ctx.PC++

	case "requiere_traduccion":
		var marco int
		pagina, offset, err := BuscarNumeroPaginaYOffset(instr[1])
		if err != nil {
			Logger.Error("Error en la obtencion del vector pagina ", "error", err)
			return
		}

		var contenido []byte
		if instr[0] == "READ" {
			if globals.ConfigCPU.CacheEntries > 0 {
				if val, hit := LeerPaginaEnCache(ctx.PID, pagina, offset); hit {
					contenido = val
				} else {
					marco, offset, err := TraducirDireccion(ctx.PID, pagina, offset) //pasa el pid y la DL
					if err != nil {
						Logger.Error("Error en traducción MMU ", "error", err)
						return
					}

					contenido, err := PedirPaginaCompleta(ctx.PID, marco, offset) 
					if err != nil {
						Logger.Error("Error leyendo memoria ", "error", err)
						return
					}

					err = AgregarACache(ctx.PID, pagina, contenido, false)
					if err != nil {
						Logger.Error("Error al agregar a la cache", "error", err)
					}	
				}
			} else {
				marco, offset, err := TraducirDireccion(ctx.PID, pagina, offset) //pasa el pid y la DL
				if err != nil {
						Logger.Error("Error en traducción MMU ", "error", err)
						return
				}
				for i := 0; i < len(instr[2]); i++ {
					
					byteDeContenido, err := LeerMemoria(ctx.PID, marco, offset) //lee un byte de memoria
					if err != nil {
						Logger.Error("Error escribiendo en memoria", "offset", offset, "error", err)
						return
					}
					contenido = append(contenido, byteDeContenido)
					offset++
					
				}
				if err != nil {
					Logger.Error("Error leyendo memoria", "error", err)
					return
				}
			}

			Logger.Info(fmt.Sprintf("PID: %d - Acción: LEER - Dirección Física: %d %d - Valor: %s", ctx.PID, marco, offset, contenido))
			fmt.Printf("PID %d: Resultado de READ: %s\n", ctx.PID, string(contenido))
			ctx.PC++

		} else if instr[0] == "WRITE" {
			if globals.ConfigCPU.CacheEntries > 0 {
				datos := instr[2]
				err := AgregarACache(ctx.PID, pagina, []byte(datos), true)
				if err != nil {
					Logger.Error("Error al agregar a la cache", "error", err)
				}
			} else {
				marco, offset, err := TraducirDireccion(ctx.PID, pagina, offset) //pasa el pid y la DL
				if err != nil {
					Logger.Error("Error en traducción MMU", "error", err)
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
			Logger.Info(fmt.Sprintf("PID: %d - Acción: ESCRIBIR - Dirección Física: %d %d - Valor: %s", ctx.PID, marco, offset, instr[1]))
			ctx.PC++
		}

	case "goto":
		var err error
		ctx.PC, err = strconv.Atoi(instr[1])
		if err != nil {
			Logger.Error("Error al convertir GOTO a entero", "error", err)
			return
		}

	case "syscall":
		LimpiarTLB()
		LimpiarCache()
		EnviarSyscallAlKernelYEsperar(*ctx, instr)

		Logger.Debug("Syscall ejecutada, proceso detenido", "pid", ctx.PID)
		return
	case "invalida":
		Logger.Warn("Instrucción desconocida", "tipo", instr[0])
	}
}

// Decode
func DecodificarInstruccion(instr string) string {
	switch instr {
	case "NOOP":
		return "noop"
	case "READ", "WRITE":
		return "requiere_traduccion"
	case "GOTO":
		return "goto"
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


// Syscall al Kernel

func EnviarSyscallAlKernelYEsperar(ctx ContextoEjecucion, instr []string) {
	motivoFinal := TraducirMotivoSyscall(instr[0])

	// Registrar canal de espera por PID
	canalesMu.Lock()
	canal := make(chan string)
	canalesContinuar[ctx.PID] = canal
	canalesMu.Unlock()

	cantidad, err := strconv.Atoi(instr[2])
	if err != nil {
		Logger.Error("Error al convertir instr[2] a int", "valor", instr[2], "error", err)
		return
	}

	// Enviar syscall al Kernel
	body := map[string]interface{}{
		"pid":    ctx.PID,
		"pc":     ctx.PC,
		"motivo": motivoFinal,
		"args1":   instr[1],
		"args2":   cantidad,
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

func NotificarInterruptAlKernel(ctx ContextoEjecucion, instr []string, motivo string) {
	body := map[string]interface{}{
		"pid":    ctx.PID,
		"pc":     ctx.PC,
		"motivo": motivo,
		// "args1":   instr[1],
		// "args2":   instr[2],
		"args1":   "",
		"args2":   0,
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
func BuscarNumeroPaginaYOffset (dirLogica string) (int, int, error) {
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

func TraducirDireccion(pid int, numeroPagina int, desplazamiento int) (int, int, error) { //traducir de DL a DF
	// Intentar TLB
	if globals.ConfigCPU.TLBEntries > 0 {
		tlbMu.Lock()
			if nil != tlb[numeroPagina]   {
				tlb[numeroPagina].Timestamp = time.Now()					
				tlbMu.Unlock()
				Logger.Info(fmt.Sprintf("PID: %d - TLB HIT - Pagina: %d", pid, numeroPagina))
				return tlb[numeroPagina].Marco, desplazamiento, nil
			}
		tlbMu.Unlock()
	}

	// TLB Miss → pedir a Memoria
	indices, err := CalcularIndices(numeroPagina)
	marco, err := SolicitarMarcoDesdeMemoria(pid, indices)
	if err != nil {
		return -1, desplazamiento, err
	}

	Logger.Info(fmt.Sprintf("PID: %d - OBTENER MARCO - Pagina: %d - Marco: %d", pid, numeroPagina, marco))
	
	if globals.ConfigCPU.TLBEntries > 0 {
		AgregarATLB(pid, numeroPagina, marco)
	}
	return marco, desplazamiento, nil
}

func CalcularIndices(pagina int) ([]int, error) {
	numLevel := globals.ConfigCPU.NumberOfLevels
	cant_entradas_tabla := globals.ConfigCPU.EntriesPerPage
	
	indices := make([]int, numLevel)
	for i := 0; i < numLevel; i++ {
		indices[i] = (pagina / potenciaEnterosPos(cant_entradas_tabla, numLevel-i)) % cant_entradas_tabla

	}
	return indices, nil
}

func potenciaEnterosPos(base int, exp int) int {
	result := 1
	for i := 0; i < exp; i++ {
		result *= base
	}
	return result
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

	nuevaEntrada := &EntradaTLB{
		// PID:       pid,
		// Pagina:    pagina,
		Marco:     marco,
		Timestamp: time.Now(), // para LRU
		TiempoDeCarga: time.Now(), // para FIFO
	}

	if len(tlb) < globals.ConfigCPU.TLBEntries {
		tlb[pagina] = nuevaEntrada
		return
	}

	var paginaAReemplazar int
	switch globals.ConfigCPU.TLBReplacement {
	case "LRU":
		var tiempoMin time.Time
		for pag, entrada := range tlb {
			if tiempoMin.IsZero() || entrada.Timestamp.Before(tiempoMin) {
				tiempoMin = entrada.Timestamp
				paginaAReemplazar = pag
			}
		}
	case "FIFO":
		var tiempoCargaMin time.Time
		for pag, entrada := range tlb {
			if tiempoCargaMin.IsZero() || entrada.TiempoDeCarga.Before(tiempoCargaMin) {
				tiempoCargaMin = entrada.TiempoDeCarga
				paginaAReemplazar = pag
			}
		}
	default:
		Logger.Warn("Algoritmo de reemplazo de TLB desconocido", "algoritmo", globals.ConfigCPU.TLBReplacement)
	}

	tlb[pagina] = nuevaEntrada

	delete(tlb, paginaAReemplazar)

}

func LimpiarTLB() {
	tlbMu.Lock()
	tlb = make(map[int]*EntradaTLB)
	tlbMu.Unlock()
}

func LeerMemoria(pid int, marco int, offset int) (byte, error) {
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
		PID    int `json:"pid"`
		Marco  int `json:"marco"`
		Offset int `json:"offset"`
		Byte   int `json:"byte"` // Llega como int desde JSON
	}

	// Decodificar
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		Logger.Error("Error decodificando respuesta JSON", "error", err)
		return 0, err
	}

	// Validar que la respuesta coincida con lo pedido
	if result.PID != pid || result.Marco != marco || result.Offset != offset {
		Logger.Error("Datos inconsistentes en respuesta de Memoria",
			"esperado_pid", pid, "recibido_pid", result.PID,
			"esperado_marco", marco, "recibido_marco", result.Marco,
			"esperado_offset", offset, "recibido_offset", result.Offset,
		)
		return 0, fmt.Errorf("datos de respuesta no coinciden con lo solicitado")
	}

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
	Logger.Debug("Escritura en memoria exitosa", "pid", pid, "marco", marco, "offset", offset, "data", data)
	return nil
}

func PedirPaginaCompleta(pid int, marco int, offset int) ([]byte, error) {
	url := fmt.Sprintf("http://%s:%d/leer-pagina-completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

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

	Logger.Info("PID: <%d> - Accion: <LEER> - Direccion Fisica: <%d %d> - Valor: <%s>", pid, marco, offset, data)

	return data, nil
}

func EscribirPaginaCompleta(pid int, marco int, offset int, contenido []byte) error {
	url := fmt.Sprintf("http://%s:%d/escribir-pagina-completa", globals.ConfigCPU.IPMemoria, globals.ConfigCPU.PuertoMemoria)

	body, err := json.Marshal(map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
		"contenido": contenido,
	})
	if err!=nil{
		Logger.Error("Error serializando datos para escritura de pagina", "error", err)
		return err
	}

	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		Logger.Error("Error enviando POST a Memoria", "url", url, "error", err)
		return err
	}
	defer resp.Body.Close()
	
	if  resp.StatusCode!=http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		Logger.Error("Respuesta de Memoria con error", "status", resp.StatusCode, "body", string(bodyBytes))
		return fmt.Errorf("error desde Memoria: %s", string(bodyBytes))
	}

	
	Logger.Info(fmt.Sprintf("PID: <%d> - Accion: <ESCRIBIR> - Direccion Fisica: <%d %d> - Valor: <%s>", pid, marco, offset, contenido))
	return nil
}

func LeerPaginaEnCache(pid int, pagina int, offset int) ([]byte, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
		if nil != cache[pagina] {
			cache[pagina].Uso = true
			Logger.Info(fmt.Sprintf("PID: %d - Cache Hit - Pagina: %d", pid, pagina))
			
			time.Sleep(time.Duration(globals.ConfigCPU.CacheDelay) * time.Millisecond) // Simular latencia de cache
			
			return cache[pagina].Contenido, true
		}
	Logger.Info(fmt.Sprintf("PID: %d - Cache Miss - Pagina: %d", pid, pagina))
	return nil, false
}

func AgregarACache(pid int, pagina int, contenido []byte, modificado bool) error {
	cacheMu.Lock()
	defer cacheMu.Unlock()

	if globals.ConfigCPU.CacheEntries == 0 {
		Logger.Warn("Cache deshabilitada, no se agrega entrada")
		return nil
	}

	nuevaEntrada := &EntradaCache{
		Contenido:  contenido,
		Modificado: modificado,
		Uso:        true,
	}
	if len(contenido) > globals.ConfigCPU.PageSize {
		Logger.Error("Contenido de la página excede el tamaño máximo permitido", "tamaño", len(contenido), "máximo", globals.ConfigCPU.PageSize)
		return fmt.Errorf("contenido de la página excede el tamaño máximo permitido: %d bytes", globals.ConfigCPU.PageSize)
	}

	if len(cache) < globals.ConfigCPU.CacheEntries {
		cache[pagina] = nuevaEntrada
		ordenCache = append(ordenCache, pagina)
		return nil
	}

	// Hay que reemplazar una página
	switch globals.ConfigCPU.CacheReplacement {
	case "CLOCK":
		for {
			idx := punteroClock % len(ordenCache)
			pag := ordenCache[idx]
			entrada := cache[pag]

			if entrada.Uso {
				entrada.Uso = false
			} else {
				// Si está modificada hay que escribirla en memoria
				if entrada.Modificado {
					marco, _, err := TraducirDireccion(pid, pag, 0) // Asegurarse de que la página esté en memoria
					if err != nil {
							return fmt.Errorf("error traduciendo dirección: %w", err)
					}
					err = EscribirPaginaCompleta(pid, marco, 0, entrada.Contenido)
					if err != nil {
						return fmt.Errorf("error escribiendo página modificada a memoria: %w", err)
					}
				}
				// Reemplazar la página
				delete(cache, pag)
				ordenCache[idx] = pagina
				cache[pagina] = nuevaEntrada
				punteroClock = (idx + 1) % len(ordenCache)
				return nil
			}

			punteroClock = (idx + 1) % len(ordenCache)
		}

	case "CLOCK-M":
		for paso := 1; paso <= 2; paso++ {
			for i := 0; i < len(ordenCache); i++ {
				idx := (punteroClock + i) % len(ordenCache)
				pag := ordenCache[idx]
				entrada := cache[pag]

				if paso == 1 && !entrada.Uso && !entrada.Modificado {
					// 0 0
					delete(cache, pag)
					ordenCache[idx] = pagina
					cache[pagina] = nuevaEntrada
					punteroClock = (idx + 1) % len(ordenCache)
					return nil
				} else if paso == 2 {
					if !entrada.Uso && entrada.Modificado {
						// 0 1
						marco, _, err := TraducirDireccion(pid, pag, 0) // Asegurarse de que la página esté en memoria
						if err != nil {
							return fmt.Errorf("error traduciendo dirección: %w", err)
						}
						err = EscribirPaginaCompleta(pid, marco, 0, entrada.Contenido)
						if err != nil {
							return fmt.Errorf("error escribiendo página modificada a memoria: %w", err)
						}
						delete(cache, pag)
						ordenCache[idx] = pagina
						cache[pagina] = nuevaEntrada
						punteroClock = (idx + 1) % len(ordenCache)
						return nil
					} else if entrada.Uso && entrada.Modificado {
						// 1 1 → poner Uso = false, pero no reemplazar aún
						entrada.Uso = false
					}
				}
			}
			// Al final del paso 2, si no reemplazaste, volvés al paso 1
			if paso == 2 {
				punteroClock = (punteroClock + 1) % len(ordenCache)
			}
		}

	default:
		Logger.Warn("Algoritmo de reemplazo de cache desconocido", "algoritmo", globals.ConfigCPU.CacheReplacement)
	}

	return nil
}

func LimpiarCache() {
	cacheMu.Lock()
	cache = make(map[int]*EntradaCache)
	cacheMu.Unlock()
}

