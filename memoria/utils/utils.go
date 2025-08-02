package utils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sisoputnfrba/tp-golang/memoria/globals"
	"github.com/sisoputnfrba/tp-golang/utils/colorLogs"
)

func ObtenerDatosMemoria(w http.ResponseWriter, r *http.Request) {
	var info globals.InfoMemoria
	info.PageSize = globals.ClientConfig.PageSize
	info.EntradasPorPagina = globals.ClientConfig.EntriesPerPage
	info.NumeroDeNiveles = globals.ClientConfig.NumberOfLevels

	w.Header().Set("Content-Type", "application/json") // Indicás que devolvés JSON
	w.WriteHeader(http.StatusOK)                       // Podés omitirlo, 200 OK es default

	if err := json.NewEncoder(w).Encode(info); err != nil {
		Logger.Error("Error al codificar respuesta JSON", "error", err)
		http.Error(w, "Error al generar respuesta", http.StatusInternalServerError)
		return
	}
}

// memoria del usuario
func InicializarEstructurasMemoria() {
	globals.MemoriaFisica = make([]byte, globals.ClientConfig.MemorySize)
	globals.TotalFrames = globals.ClientConfig.MemorySize / globals.ClientConfig.PageSize
	globals.BitmapMarcos = make([]bool, globals.TotalFrames)
}

// --- Inicializacin del Proceso ---
func InicializarProceso(w http.ResponseWriter, r *http.Request) {
	var info globals.InfoInstruccionesProceso

	if err := json.NewDecoder(r.Body).Decode(&info); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de inicializacion: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	err := InicializarProcesoEnMemoria(info)
	if err != nil {
		http.Error(w, "NO_OK", http.StatusConflict) // 409 indica "conflicto de recursos"
		return
	}

	InicializarMetricas(info.Pcb.Pid)

	err = LeerInstruccionesProceso(info) //leer instrucciones del proceso y guardarlas en la matriz de instrucciones
	if err != nil {
		http.Error(w, "error al leer instrucciones", http.StatusInternalServerError)
		return
	}

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	Logger.Info(fmt.Sprintf("## PID: <%d> - Proceso Creado - Tamanio: <%d>", info.Pcb.Pid, info.Tamanio))

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func ObtenerTodosLosMarcosAsignados(pid int) ([]int, error) {
	globals.MutexTablasDeMemoria.RLock()
	defer globals.MutexTablasDeMemoria.RUnlock()

	tabla, ok := globals.TablasDeMemoria[pid]
	if !ok {
		return nil, fmt.Errorf("proceso no encontrado")
	}

	marcos := make([]int, 0, len(tabla.MarcosAsignados))
	for marco := range tabla.MarcosAsignados {
		marcos = append(marcos, marco)
	}
	return marcos, nil
}

// reservar Marcos
// Crear tabla raiz
func InicializarProcesoEnMemoria(info globals.InfoInstruccionesProceso) error {
	globals.MutexTablasDeMemoria.Lock()
	defer globals.MutexTablasDeMemoria.Unlock()

	//0.Validar si ya existe el proceso en memoria
	if _, exists := globals.TablasDeMemoria[info.Pcb.Pid]; exists {
		Logger.Debug("Kernel intento inicializar un proceso ya creado")
		return fmt.Errorf("proceso con PID %d ya existe en memoria", info.Pcb.Pid)
	}

	//1. Reservar marcos(ReservarMarcoDeProceso ya se encarga de calcular marcos necesarios y si entra en memoria)
	marcos, err := ReservarMarcosDeProceso(info.Pcb.Pid, info.Tamanio)
	if err != nil {
		err := fmt.Errorf("error al reservar marcos para el proceso PID %d: %s", info.Pcb.Pid, err)
		Logger.Debug(fmt.Sprintf("Fallo al reservar marcos: %s", err))
		return err
	}

	//2. Crear estructura vacia
	globals.TablasDeMemoria[info.Pcb.Pid] = &globals.TablaPorProceso{
		TablaRaiz:       make(globals.TablaNivel),
		MarcosAsignados: make(map[int]bool),
	}

	//3. Guardar listas de marcos asignados en la tabla del proceso
	for _, marco := range marcos {
		globals.TablasDeMemoria[info.Pcb.Pid].MarcosAsignados[marco] = false //marcos libre, pero asignados al proceso
	}
	Logger.Debug(fmt.Sprintf("## PID: <%d> - Marcos Reservados: %v", info.Pcb.Pid, globals.TablasDeMemoria[info.Pcb.Pid].MarcosAsignados))

	marcosLibres := ContarMarcosLibres()
	Logger.Debug(fmt.Sprintf("Espacio libre: %d", marcosLibres*globals.ClientConfig.PageSize))

	return nil
}

func InicializarMetricas(pid int) {
	globals.MutexMetricasPorProceso.Lock()
	defer globals.MutexMetricasPorProceso.Unlock()

	if _, exists := globals.MetricasPorProceso[pid]; !exists {
		globals.MetricasPorProceso[pid] = &globals.Metricas{
			AccesosTP:      0,
			Instrucciones:  0,
			BajadasSwap:    0,
			SubidasMemoria: 0,
			Lecturas:       0,
			Escrituras:     0,
		}
	}
}

// Dividir la memoria en marcos
// devuelve una porcion de memoria correspondiente al marco dado
func ObtenerContenidoMarco(n int) ([]byte, error) {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	if n < 0 || n >= globals.TotalFrames {
		return nil, fmt.Errorf("marco fuera de rango: %d", n)
	}

	inicio := n * globals.ClientConfig.PageSize
	fin := inicio + globals.ClientConfig.PageSize

	return globals.MemoriaFisica[inicio:fin], nil
}

func EscribirMarcoCompleto(marco int, pid int, contenido []byte) error {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	if len(contenido) != globals.ClientConfig.PageSize {
		err := fmt.Errorf("contenido distinto de tamanio de pagina")
		return err
	}
	if marco < 0 || marco >= globals.TotalFrames {
		return fmt.Errorf("marco fuera de rango: %d", marco)
	}

	inicio := marco * globals.ClientConfig.PageSize
	fin := inicio + globals.ClientConfig.PageSize

	copy(globals.MemoriaFisica[inicio:fin], contenido)

	return nil
}

func ReservarMarcosDeProceso(pid int, tamanio int) ([]int, error) {
	paginasNecesarias, err := CalcularMarcosNecesarios(tamanio, globals.ClientConfig.PageSize)
	if err != nil {
		return nil, fmt.Errorf("error al calcular paginas necesarias: %s", err)
	}
	if paginasNecesarias == 0 {
		return nil, nil // Si no se necesitan paginas, no se reservan
	}

	marcosLibres := ContarMarcosLibres()
	if marcosLibres < paginasNecesarias {
		return nil, fmt.Errorf("no hay suficientes marcos libres: necesita %d, hay %d", paginasNecesarias, marcosLibres)
	}

	marcosReservados := make([]int, 0, paginasNecesarias)

	for i := 0; i < paginasNecesarias; i++ {
		marco, err := ReservarYDevolverMarcoLibre()
		if err != nil {
			LiberarMarcos(marcosReservados)
			return nil, fmt.Errorf("error al reservar marco para pagina %d: %s", i, err)
		}
		marcosReservados = append(marcosReservados, marco)
	}

	return marcosReservados, nil
}

func ReservarYDevolverMarcoLibre() (int, error) {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()
	for i := 0; i < globals.TotalFrames; i++ {
		if !globals.BitmapMarcos[i] {
			globals.BitmapMarcos[i] = true
			return i, nil
		}
	}
	err := fmt.Errorf("no hay marcos libres")
	return -1, err
}

func LiberarMarcos(marcos []int) error {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	for _, m := range marcos {
		if m < 0 || m >= globals.TotalFrames {
			return fmt.Errorf("marco fuera de rango: %d", m)
		}
		if !globals.BitmapMarcos[m] {
			Logger.Debug(fmt.Sprintf("el marco %d ya estaba libre", m))
		}
		Logger.Debug(fmt.Sprintf("Liberando marco %d", m))
		globals.BitmapMarcos[m] = false
	}
	return nil
}

func ContarMarcosLibres() int {
	libres := 0
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()
	for i := 0; i < len(globals.BitmapMarcos); i++ {
		if !globals.BitmapMarcos[i] {
			libres++
		}
	}
	return libres
}

// Dado un indice de entradas de tabla, devuelve el marco fisico correspondiente
func DevolverMarcoPorIndice(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid     int   `json:"pid"`
		Indices []int `json:"indices"`
	}
	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		http.Error(w, "error de formato", http.StatusBadRequest)
		return
	}
	// Validar que el PID exista
	marco, err := ObtenerMarcoDesdeIndices(peticion.Pid, peticion.Indices)
	if err != nil {
		marcoLibre, err := ObtenerMarcoLibreDeProceso(peticion.Pid)
		if err != nil {
			http.Error(w, fmt.Sprintf("error al obtener marco libre: %s", err), http.StatusInternalServerError)
			return
		}

		err = AsignarPagina(globals.TablasDeMemoria[peticion.Pid].TablaRaiz, peticion.Indices, marcoLibre)
		if err != nil {
			http.Error(w, fmt.Sprintf("error al asignar pagina: %s", err), http.StatusInternalServerError)
			return
		}
		marco, err = ObtenerMarcoDesdeIndices(peticion.Pid, peticion.Indices)
		if err != nil {
			http.Error(w, fmt.Sprintf("error al obtener marco: %s", err), http.StatusInternalServerError)
			return
		}
	}

	resp := map[string]int{"marco": marco}
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)

	Logger.Debug(fmt.Sprintf("PID %d - marco obtenido desde indices %v: %d", peticion.Pid, peticion.Indices, marco))
}

func ObtenerMarcoLibreDeProceso(pid int) (int, error) {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	proceso, ok := globals.TablasDeMemoria[pid]
	if !ok {
		return -1, fmt.Errorf("proceso %d no encontrado", pid)
	}
	marcos := proceso.MarcosAsignados

	for marco, ocupado := range marcos {
		if !ocupado {
			// Encontramos un marco libre
			marcos[marco] = true
			return marco, nil
		}
	}

	return -1, fmt.Errorf("no hay marcos libres para el proceso %d", pid)
}

// Retorna error si ocurre algun problema en la asignacion.
func AsignarPagina(tabla globals.TablaNivel, indices []int, marco int) error {
	niveles := globals.ClientConfig.NumberOfLevels

	// Recorremos todos los niveles excepto el ultimo
	for i := 0; i < niveles-1; i++ {
		indice := indices[i] //entrada del nivel i

		// Si no existe la entrada en este nivel, la creamos
		if _, ok := tabla[indice]; !ok {
			tabla[indice] = &globals.EntradaTabla{
				Presente: true,
				Subtabla: &globals.TablaNivel{},
			}
		}

		entrada := tabla[indice]

		// Si ya existe pero no tiene subtabla (error de estructura)
		if entrada.Subtabla == nil {
			return fmt.Errorf("estructura invalida: nivel intermedio sin subtabla en indice %d", indice)
		}

		// Bajamos un nivel
		tabla = *entrada.Subtabla
	}

	// Ultimo nivel: asignamos el marco
	indiceFinal := indices[niveles-1]

	// Si no existe la entrada, la creamos
	if _, ok := tabla[indiceFinal]; !ok {
		tabla[indiceFinal] = &globals.EntradaTabla{}
	}

	tabla[indiceFinal].Presente = true
	tabla[indiceFinal].Marco = marco
	tabla[indiceFinal].Subtabla = nil

	return nil
}

// ObtenerMarcoDesdeIndices recibe un PID y un slice de indices jerarquicos
// y devuelve el marco fisico correspondiente a esos indices.
func ObtenerMarcoDesdeIndices(pid int, indices []int) (int, error) {
	globals.MutexTablasDeMemoria.RLock()
	proceso, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		return -1, fmt.Errorf("no se encontro el proceso con PID %d", pid)
	}

	tabla := proceso.TablaRaiz

	for i := 0; i < len(indices); i++ {
		indice := indices[i]
		entrada, ok := tabla[indice]

		if !ok || !entrada.Presente {
			return -1, fmt.Errorf("entrada no presente en nivel %d, indice %d", i, indice)
		}

		time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

		globals.MutexMetricasPorProceso.Lock()
		globals.MetricasPorProceso[pid].AccesosTP++
		globals.MutexMetricasPorProceso.Unlock()

		if i == len(indices)-1 {
			return entrada.Marco, nil
		}

		if entrada.Subtabla == nil {
			return -1, fmt.Errorf("subtabla faltante en nivel %d", i)
		}

		tabla = *entrada.Subtabla
	}

	return -1, fmt.Errorf("no se pudo obtener el marco")
}

func ObtenerMarcosOrdenadosDeProceso(pid int) ([]globals.OrdenDeSwap, error) {
	globals.MutexTablasDeMemoria.Lock()
	defer globals.MutexTablasDeMemoria.Unlock()

	proceso, ok := globals.TablasDeMemoria[pid]

	if !ok {
		return nil, fmt.Errorf("proceso con PID %d no encontrado", pid)
	}

	marcosOrdenados := RecorrerTablaRecursivamente(proceso.TablaRaiz, []int{})

	Logger.Debug(fmt.Sprintf("## PID: %d - Marquitos encontrados: %v", pid, marcosOrdenados))

	if len(marcosOrdenados) == 0 {
		Logger.Debug(fmt.Sprintf("el proceso PID %d no tiene marcos asignados", pid))
		return nil, nil
	}

	return marcosOrdenados, nil
}

func RecorrerTablaRecursivamente(tabla globals.TablaNivel, rutaActual []int) []globals.OrdenDeSwap {
	var resultado []globals.OrdenDeSwap

	for indice, entrada := range tabla {
		if entrada == nil {
			continue
		}

		nuevaRuta := append([]int{}, rutaActual...)
		nuevaRuta = append(nuevaRuta, indice)

		if entrada.Subtabla != nil {
			resultado = append(resultado, RecorrerTablaRecursivamente(*entrada.Subtabla, nuevaRuta)...)
		} else if entrada.Presente {
			Logger.Debug(fmt.Sprintf("Marco presente en ruta %v: marco=%d", nuevaRuta, entrada.Marco))
			resultado = append(resultado, globals.OrdenDeSwap{
				Indices: nuevaRuta,
				Marco:   entrada.Marco,
			})
		}
	}

	return resultado
}

func CalcularMarcosNecesarios(tamanio int, pageSize int) (int, error) {
	if tamanio < 0 {
		return 0, fmt.Errorf("el tamanio del proceso no puede ser menor que 0: %d", tamanio)
	}

	if tamanio == 0 {
		return 0, nil // Si el tamanio es 0, no se necesitan marcos
	}

	if tamanio%pageSize == 0 {
		return tamanio / pageSize, nil
	}
	return tamanio/pageSize + 1, nil
}

// OPERACIONES DE CPU
// --- Leer Direccion Fisica ---
func LeerDireccionFisica(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid    int `json:"pid"`
		Marco  int `json:"marco"`
		Offset int `json:"offset"`
	}
	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de lectura: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	globals.MutexTablasDeMemoria.RLock()
	if !globals.TablasDeMemoria[peticion.Pid].MarcosAsignados[peticion.Marco] {
		Logger.Debug(fmt.Sprintf("error marco no corresponde al proceso %d", peticion.Pid))
		return
	}
	globals.MutexTablasDeMemoria.RUnlock()

	marcoContenido, err := ObtenerContenidoMarco(peticion.Marco)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al obtener marco %d: %s", peticion.Marco, err))
		return
	}

	byteLeido, err := BuscarByteEnMarco(marcoContenido, peticion.Offset)

	if err != nil {
		Logger.Error(fmt.Sprintf("error al buscar byte en marco %d, offset %d: %s", peticion.Marco, peticion.Offset, err))
		http.Error(w, "error al buscar byte en marco", http.StatusInternalServerError)
		return
	}
	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[peticion.Pid].Lecturas++
	globals.MutexMetricasPorProceso.Unlock()

	EnviarRespuestaLectura(w, peticion.Pid, peticion.Marco, peticion.Offset, byteLeido)

	Logger.Debug(fmt.Sprintf("## PID: <%d> - Lectura - Dir. Fisica: %d - Offset: %d - Byte: %d", peticion.Pid, peticion.Marco*globals.ClientConfig.PageSize, peticion.Offset, byteLeido))
	Logger.Info(fmt.Sprintf("## PID: <%d> - <Lectura> - Dir. Fisica: %d%d - Tamanio: %d", peticion.Pid, peticion.Marco, peticion.Offset, globals.ClientConfig.PageSize))
}

func BuscarByteEnMarco(contenidoMarco []byte, offset int) (byte, error) {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	if offset < 0 || offset >= len(contenidoMarco) {
		return 0, fmt.Errorf("offset fuera de rango: %d", offset)
	}
	byteLeido := contenidoMarco[offset]
	return byteLeido, nil
}

// Enviar Byte Leido al CPU
func EnviarRespuestaLectura(w http.ResponseWriter, pid int, marco int, offset int, byteLeido byte) {

	response := map[string]interface{}{
		"pid":    pid,
		"marco":  marco,
		"offset": offset,
		"byte":   int(byteLeido),
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(response); err != nil {
		Logger.Error(fmt.Sprintf("error al enviar respuesta de lectura: %s", err))
		http.Error(w, "error al enviar respuesta", http.StatusInternalServerError)
		return
	}
}

// --- Escribir Direccion Fisica (Escribir por Bytes) ---
func EscribirDireccionFisica(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid    int  `json:"pid"`
		Marco  int  `json:"marco"`
		Offset int  `json:"offset"`
		Byte   byte `json:"byte"`
	}
	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de escritura: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}
	globals.MutexTablasDeMemoria.Lock()
	if !globals.TablasDeMemoria[peticion.Pid].MarcosAsignados[peticion.Marco] {
		Logger.Error(fmt.Sprintf("error marco no corresponde al proceso %d", peticion.Pid))
		http.Error(w, "marco no corresponde al PID", http.StatusInternalServerError)
		globals.MutexTablasDeMemoria.Unlock()
		return
	}

	globals.MutexTablasDeMemoria.Unlock()

	marcoContenido, err := ObtenerContenidoMarco(peticion.Marco)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al obtener marco %d: %s", peticion.Marco, err))
		return
	}

	contenidoMarco, err := EscribirByteEnMarco(marcoContenido, peticion.Offset, peticion.Byte)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al escribir byte en marco %d, offset %d: %s", peticion.Marco, peticion.Offset, err))
		http.Error(w, "error al escribir byte en marco", http.StatusInternalServerError)
		return
	}
	EscribirMarcoCompleto(peticion.Marco, peticion.Pid, contenidoMarco)

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[peticion.Pid].Escrituras++
	globals.MutexMetricasPorProceso.Unlock()

	Logger.Debug(fmt.Sprintf("## PID: %d - Escritura - Dir. Fisica: %d - Offset: %d - Byte: %s", peticion.Pid, peticion.Marco*globals.ClientConfig.PageSize, peticion.Offset, string(peticion.Byte)))
	Logger.Info(fmt.Sprintf("## PID: <%d> - <Escritura> - Dir. Fisica: %d%d - Tamanio: %d", peticion.Pid, peticion.Marco, peticion.Offset, globals.ClientConfig.PageSize))
	w.WriteHeader(http.StatusOK)
}

func EscribirByteEnMarco(contenidoMarco []byte, offset int, byteEscrito byte) ([]byte, error) {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	if offset < 0 || offset >= len(contenidoMarco) {
		return nil, fmt.Errorf("offset fuera de rango: %d", offset)
	}
	contenidoMarco[offset] = byteEscrito

	return contenidoMarco, nil
}

// --- Leer Marco ---
func LeerPagina(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid    int `json:"pid"`
		Marco  int `json:"marco"`
		Offset int `json:"offset"`
	}

	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de lectura de pagina: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	if peticion.Offset != 0 {
		Logger.Error(fmt.Sprintf("error al leer pagina: offset debe ser inicio de pagina, fue recibido %d", peticion.Offset))
		http.Error(w, "offset debe ser 0", http.StatusBadRequest)
		return
	}

	marcoContenido, err := ObtenerContenidoMarco(peticion.Marco)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al obtener marco %d: %s", peticion.Marco, err))
		http.Error(w, "error al obtener marco", http.StatusInternalServerError)
		return
	}

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[peticion.Pid].Lecturas++
	globals.MutexMetricasPorProceso.Unlock()

	Logger.Debug(fmt.Sprintf("## PID: %d - Lectura de pagina - Marco: %d - Contenido: %s", peticion.Pid, peticion.Marco, marcoContenido))
	Logger.Info(fmt.Sprintf("## PID: <%d> - <Lectura> - Dir. Fisica: %d%d - Tamanio: %d", peticion.Pid, peticion.Marco, peticion.Offset, globals.ClientConfig.PageSize))

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(marcoContenido)
}

// -- Escribir Marco ---
func EscribirPagina(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid       int    `json:"pid"`
		Marco     int    `json:"marco"`
		Offset    int    `json:"offset"`
		Contenido []byte `json:"contenido"` // Contenido a escribir en el marco
	}

	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de lectura de pagina: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	if peticion.Offset != 0 {
		Logger.Error(fmt.Sprintf("error al leer pagina: offset debe ser inicio de pagina, fue recibido %d", peticion.Offset))
		http.Error(w, "offset debe ser 0", http.StatusBadRequest)
		return
	}

	EscribirMarcoCompleto(peticion.Marco, peticion.Pid, peticion.Contenido)

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[peticion.Pid].Escrituras++
	globals.MutexMetricasPorProceso.Unlock()

	Logger.Debug(fmt.Sprintf("## PID: %d - Escritura de pagina - Marco: %d - Tamanio: %d", peticion.Pid, peticion.Marco, len(peticion.Contenido)))
	Logger.Info(fmt.Sprintf("## PID: <%d> - <Escritura> - Dir. Fisica: %d%d - Tamanio: %d", peticion.Pid, peticion.Marco, peticion.Offset, globals.ClientConfig.PageSize))

	w.WriteHeader(http.StatusOK)
}

// --- Suspension del Proceso ---
func SuspenderProceso(w http.ResponseWriter, r *http.Request) {
	var data struct {
		Pid int `json:"pid"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de suspension: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}
	pid := data.Pid
	// Verificar si el proceso existe en la memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		Logger.Error(fmt.Sprintf("proceso PID %d no encontrado para suspension", pid))
		http.Error(w, "proceso no encontrado", http.StatusNotFound)
		return
	}

	// Guardar el proceso en SWAP primero para no perder datos
	err := GuardarProcesoEnSwap(pid)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al guardar el proceso PID %d en SWAP: %s", pid, err))
		http.Error(w, "error al guardar en SWAP", http.StatusInternalServerError)
		return
	}

	// Luego liberar la memoria
	marcosLiberados, err := LiberarMemoriaFisica(pid)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al liberar memoria del proceso PID %d: %s", pid, err))
		http.Error(w, "error al liberar memoria", http.StatusInternalServerError)
		return
	}

	time.Sleep(time.Duration(globals.ClientConfig.SwapDelay) * time.Millisecond)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[pid].BajadasSwap++
	globals.MutexMetricasPorProceso.Unlock()

	Logger.Info(fmt.Sprintf("## PID <%d> - Proceso Suspendido - Tamanio Liberado: %d", pid, (marcosLiberados * globals.ClientConfig.PageSize)))

	marcosLibres := ContarMarcosLibres()
	Logger.Debug(fmt.Sprintf("Espacio libre: %d", marcosLibres*globals.ClientConfig.PageSize))

	w.WriteHeader(http.StatusOK)
}

func LiberarMemoriaFisica(pid int) (int, error) {
	marcosAsignados, err := ObtenerTodosLosMarcosAsignados(pid)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al obtener marcos del proceso PID %d: %s", pid, err))
		return -1, err
	}

	Logger.Debug(fmt.Sprintf("Liberando memoria fisica del proceso PID %d, marcos: %v", pid, marcosAsignados))

	if len(marcosAsignados) == 0 {
		Logger.Warn("Se intentó liberar memoria física pero no había nada para liberar")
		return 0, nil
	}

	err = LiberarMarcos(marcosAsignados)
	if err != nil {
		return -1, fmt.Errorf("error al liberar uno o más marcos del proceso PID %d: %s", pid, err)
	}

	// ✅ Eliminar del mapa de marcos asignados del proceso
	globals.MutexTablasDeMemoria.Lock()
	if proceso, ok := globals.TablasDeMemoria[pid]; ok {
		for _, marco := range marcosAsignados {
			delete(proceso.MarcosAsignados, marco)
		}
	}
	globals.MutexTablasDeMemoria.Unlock()

	Logger.Debug(fmt.Sprintf("Memoria liberada para el proceso PID %d", pid))
	Logger.Debug(fmt.Sprintf("Memoria liberada: %d", len(marcosAsignados)*globals.ClientConfig.PageSize))

	return len(marcosAsignados), nil
}

// --- Des-Suspension del Proceso ---
func DesSuspenderProceso(w http.ResponseWriter, r *http.Request) {
	var req globals.PIDRequest

	Logger.Debug("llego notificacion de des-suspension")
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de des-suspension: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}
	pid := req.PID
	// Verificar si el proceso ya esta en memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		Logger.Warn(fmt.Sprintf("proceso PID %d ya esta en memoria, no se puede des-suspender", pid))
		http.Error(w, "proceso ya en memoria", http.StatusConflict)
		return
	}
	Logger.Debug("Log antes de que cargue el proceso desde swap")
	// Cargar el proceso desde SWAP
	marcosAsignados, err := CargarProcesoDesdeSwap(pid)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al cargar el proceso PID %d desde SWAP. Error: %s", pid, err))
		http.Error(w, "error al cargar desde SWAP", http.StatusInternalServerError)
		return
	}

	Logger.Debug("Cargo el proceos de swap")
	time.Sleep(time.Duration(globals.ClientConfig.SwapDelay) * time.Millisecond)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[pid].SubidasMemoria++
	globals.MutexMetricasPorProceso.Unlock()

	Logger.Info(fmt.Sprintf("## PID <%d> - Proceso Des-suspendido - Tamanio asignado: %d", pid, (marcosAsignados * globals.ClientConfig.PageSize)))

	marcosLibres := ContarMarcosLibres()
	Logger.Debug(fmt.Sprintf("Espacio libre: %d", marcosLibres*globals.ClientConfig.PageSize))

	w.WriteHeader(http.StatusOK)
}

// --- Finalizacion del Proceso ---
func FinalizarProceso(w http.ResponseWriter, r *http.Request) {
	type avisoKernel struct {
		Pid int
	}

	var aviso avisoKernel

	if err := json.NewDecoder(r.Body).Decode(&aviso); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de finalizacion: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Verificar si el proceso existe en la memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[aviso.Pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		Logger.Error(fmt.Sprintf("proceso PID %d no encontrado para finalizacion", aviso.Pid))
		http.Error(w, "proceso no encontrado", http.StatusNotFound)
		return
	}

	// Liberar la memoria del proceso
	marcos, err := LiberarMemoriaFisica(aviso.Pid)
	Logger.Debug(fmt.Sprintf("## cta marcos a liberar %d", marcos))
	if err != nil {
		Logger.Error(fmt.Sprintf("error al liberar memoria del proceso PID %d: %s", aviso.Pid, err))
		http.Error(w, "error al liberar memoria", http.StatusInternalServerError)
		return
	}

	if ok := globals.ProcesosEnSwap[aviso.Pid]; ok != nil {
		if err := EliminarProcesoDeSwap(aviso.Pid); err != nil {
			Logger.Error(fmt.Sprintf("error al liberar memoria en SWAP del proceso PID %d: %s", aviso.Pid, err))
			http.Error(w, "error al liberar memoria en SWAP", http.StatusInternalServerError)
			return
		}
	}

	// Eliminar el proceso de la tabla de memoria
	globals.MutexTablasDeMemoria.Lock()
	delete(globals.TablasDeMemoria, aviso.Pid)
	globals.MutexTablasDeMemoria.Unlock()

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	Logger.Debug(fmt.Sprintf("Proceso PID %d finalizado correctamente", aviso.Pid))

	metricas := globals.MetricasPorProceso[aviso.Pid]
	MostrarMetricasComoTabla(aviso.Pid, *metricas)

	marcosLibres := ContarMarcosLibres()

	Logger.Debug(fmt.Sprintf("## Mensaje antes de enviar OK - PID: %d - Proceso Finalizado - Tamanio: %d", aviso.Pid, marcos*globals.ClientConfig.PageSize))

	Logger.Debug(fmt.Sprintf("Espacio libre: %d", marcosLibres*globals.ClientConfig.PageSize))

	w.WriteHeader(http.StatusOK)
}

func MostrarMetricasComoTabla(pid int, metricas globals.Metricas) {
	const (
		Reset  = "\033[0m"
		Grey   = "\033[90m"
		Green  = "\033[32m"
		Orange = "\033[38;5;214m"
		White  = "\033[97m"
	)

	header := fmt.Sprintf("%s## (%d) - Metricas:%s", Orange, pid, Reset)
	Logger.Info(header)

	// Tabla con nombre de métrica + valor
	Logger.Info(fmt.Sprintf("%sAccesos TP:       	%s%d", White, Orange, metricas.AccesosTP))
	Logger.Info(fmt.Sprintf("%sInstrucciones:    	%s%d", White, Orange, metricas.Instrucciones))
	Logger.Info(fmt.Sprintf("%sBajadas a SWAP:   	%s%d", White, Orange, metricas.BajadasSwap))
	Logger.Info(fmt.Sprintf("%sSubidas a Memoria:	%s%d", White, Orange, metricas.SubidasMemoria))
	Logger.Info(fmt.Sprintf("%sLecturas Memoria: 	%s%d", White, Orange, metricas.Lecturas))
	Logger.Info(fmt.Sprintf("%sEscrituras Memoria:	%s%d", White, Orange, metricas.Escrituras))
}

func EliminarProcesoDeSwap(pid int) error {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	path := globals.ClientConfig.SwapfilePath

	file, err := os.OpenFile(path, os.O_RDWR, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()
	Logger.Debug("Se abrio el archivo")

	mapaSwap, err := CargarMapaDeSwap(pid)
	if err != nil {
		return fmt.Errorf("error al cargar mapa de SWAP para PID %d: %s", pid, err)
	}

	if _, err := file.Seek(int64(mapaSwap.Base), io.SeekStart); err != nil {
		return fmt.Errorf("error al posicionarse en SWAP: %s", err)
	}

	if err := LiberarMemoriaSwap(pid); err != nil {
		return err
	}

	if err := LimpiarRangoEnArchivo(file, mapaSwap.Base, mapaSwap.Limite); err != nil {
		return err
	}

	return nil
}

// --------------------------------------------------------
// ===========Memoria Sistema=========================
func LeerInstruccionesProceso(info globals.InfoInstruccionesProceso) error {
	// Abrir el archivo recibido
	globals.MutexArchivoInstrucciones.Lock()
	file, err := os.Open(globals.ClientConfig.ScriptPath + info.Path)
	globals.MutexArchivoInstrucciones.Unlock()

	if err != nil {
		Logger.Error("error al abrir archivo %s: %v", info.Path, err)
		return err
	}

	defer file.Close()

	// Leer linea por linea
	var instrucciones []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		instrucciones = append(instrucciones, scanner.Text())
	}

	if err := scanner.Err(); err != nil {
		Logger.Error("Error al leer archivo %s: %v", info.Path, err)
		return err
	}

	// Guardar instrucciones en la matriz global
	globals.MutexInstruccionesPorProceso.Lock()
	globals.InstruccionesPorProceso[info.Pcb.Pid] = instrucciones
	globals.MutexInstruccionesPorProceso.Unlock()

	//log de proceso creado
	Logger.Debug(fmt.Sprintf("Archivo cargado: PID %d, %d instrucciones", info.Pcb.Pid, len(instrucciones)))
	return nil
}

func RecibirSolicitudDeIntruccionDeCPU(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid            int `json:"pid"`
		NroInstruccion int `json:"nroInstruccion"`
	}

	// Decodificar el JSON recibido
	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		// Si el JSON no es valido o falta algun campo, responde con error(400)
		http.Error(w, "formato invalido", http.StatusBadRequest)
		return
	}

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	globals.MutexInstruccionesPorProceso.RLock()
	instrucciones, ok := globals.InstruccionesPorProceso[peticion.Pid]
	globals.MutexInstruccionesPorProceso.RUnlock()

	if !ok {
		// Si el PID no existe en la matriz, responde con error(404)
		http.Error(w, "PID no encontrado", http.StatusNotFound)
		return
	}

	if peticion.NroInstruccion < 0 || peticion.NroInstruccion >= len(instrucciones) {
		// Si el numero de instruccion esta fuera de rango, responde con error(400)
		http.Error(w, "numero de instruccion fuera de rango", http.StatusBadRequest)
		return
	}

	// Si todo esta bien, devuelve la instruccion solicitada
	instruccion := instrucciones[peticion.NroInstruccion]

	// Responde con la instruccion en formato JSON
	resp := map[string]string{"instruccion": instruccion}
	json.NewEncoder(w).Encode(resp)

	globals.MutexMetricasPorProceso.Lock()
	globals.MetricasPorProceso[peticion.Pid].Instrucciones++
	globals.MutexMetricasPorProceso.Unlock()

	Logger.Info(fmt.Sprintf("## PID: <%d> - Obtener instruccion: <%d> - Instruccion: <%s>", peticion.Pid, peticion.NroInstruccion, instruccion))
}

//========== Memoria SWAP ============================

// Guardar un proceso suspendido en SWAP
func GuardarProcesoEnSwap(pid int) error {

	path := globals.ClientConfig.SwapfilePath

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("error al crear directorios del archivo SWAP: %s", err)
	}

	// Abrir o crear el archivo SWAP
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()

	// Verificar si ya esta en el mapa
	if ProcesoYaExisteEnSwap(pid) {
		return fmt.Errorf("proceso PID %d ya esta en SWAP", pid)
	}

	// Ir al final para obtener posicion de inicio (base)
	base, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("error al posicionarse al final del archivo SWAP: %s", err)
	}

	ordenMarcos, err := EscribirMarcosEnOrden(file, pid)
	if err != nil {
		return fmt.Errorf("error al escribir paginas en SWAP: %s", err)
	}

	// Posicion final (limite)
	limite, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return fmt.Errorf("error al obtener la posicion final del archivo SWAP: %s", err)
	}

	// Guardar en el mapa de procesos en SWAP
	GuardarEnMapaDeSwap(pid, base, limite, ordenMarcos)

	Logger.Debug(fmt.Sprintf("proceso PID %d guardado correctamente en SWAP", pid))
	return nil
}

func ProcesoYaExisteEnSwap(pid int) bool {
	_, existe := globals.ProcesosEnSwap[pid]
	return existe
}

func EscribirMarcosEnOrden(file *os.File, pid int) ([]globals.OrdenDeSwap, error) {
	tamPagina := globals.ClientConfig.PageSize

	ordenMarcos, err := ObtenerMarcosOrdenadosDeProceso(pid)
	if err != nil {
		return nil, fmt.Errorf("error al obtener marcos ordenados del proceso PID %d: %w", pid, err)
	}

	marcosAsignados, err := ObtenerTodosLosMarcosAsignados(pid)
	if err != nil {
		return nil, fmt.Errorf("error al obtener marcos asignados del proceso PID %d: %w", pid, err)
	}

	// Crear un mapa solo con los marcos que tienen ruta (Indices no nulos)
	marcosConRuta := make(map[int]bool)
	for _, om := range ordenMarcos {
		if om.Indices != nil {
			marcosConRuta[om.Marco] = true
		}
	}

	// Agregar al final los marcos sin ruta
	for _, marco := range marcosAsignados {
		if !marcosConRuta[marco] {
			ordenMarcos = append(ordenMarcos, globals.OrdenDeSwap{
				Indices: nil,
				Marco:   marco,
			})
		}
	}

	// Ahora escribir los marcos en orden
	for _, om := range ordenMarcos {
		contenido, err := ObtenerContenidoMarco(om.Marco)
		if err != nil {
			return nil, fmt.Errorf("error al obtener contenido del marco %d: %w", om.Marco, err)
		}

		// Asegurarse de escribir toda la página
		if len(contenido) < tamPagina {
			relleno := make([]byte, tamPagina-len(contenido))
			contenido = append(contenido, relleno...)
		}

		_, err = file.Write(contenido)
		if err != nil {
			return nil, fmt.Errorf("error al escribir contenido del marco %d en archivo: %w", om.Marco, err)
		}
	}

	return ordenMarcos, nil
}

func GuardarEnMapaDeSwap(pid int, base int64, limite int64, orden []globals.OrdenDeSwap) {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()
	globals.ProcesosEnSwap[pid] = &globals.InfoProcesoSWAP{
		Pid:    pid,
		Base:   base,
		Limite: limite,
		Orden:  orden,
	}
}

// Devuelve struct con base y limite de un proceso en SWAP
func CargarMapaDeSwap(pid int) (globals.InfoProcesoSWAP, error) {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()
	mapaSwap := globals.ProcesosEnSwap[pid]
	if mapaSwap == nil {
		return globals.InfoProcesoSWAP{}, fmt.Errorf("proceso PID %d no encontrado en SWAP", pid)
	}

	return *mapaSwap, nil
}

// Cargar desde SWAP un proceso suspendido
func CargarProcesoDesdeSwap(pid int) (int, error) {

	path := globals.ClientConfig.SwapfilePath

	file, err := os.OpenFile(path, os.O_RDWR, 0666)
	if err != nil {
		return 0, fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()
	Logger.Debug("Se abrio el archivo SWAP")

	mapaSwap, err := CargarMapaDeSwap(pid)
	if err != nil {
		return 0, fmt.Errorf("error al cargar mapa de SWAP para PID %d: %s", pid, err)
	}
	Logger.Debug(("Se cargo el mapa interno de SWAP"))
	if _, err := file.Seek(int64(mapaSwap.Base), io.SeekStart); err != nil {
		return 0, fmt.Errorf("error al posicionarse en SWAP: %s", err)
	}
	Logger.Debug("Se posicio en la posicion requerida")

	datosProceso, err := LeerProcesoDesdeSWAP(file, int(mapaSwap.Base), int(mapaSwap.Limite))
	if err != nil {
		return 0, err
	}
	Logger.Debug("Se leyo correctamente el archivo SWAP")

	var marcos []int

	globals.MutexTablasDeMemoria.Lock()
	proceso, existe := globals.TablasDeMemoria[pid]
	if !existe {
		globals.MutexTablasDeMemoria.Unlock()
		return 0, fmt.Errorf("el proceso PID %d no tiene tabla de memoria cargada", pid)
	}

	for i := 0; i < len(mapaSwap.Orden); i++ {
		marco, err := ReservarYDevolverMarcoLibre()
		if err != nil {
			globals.MutexTablasDeMemoria.Unlock()
			return 0, fmt.Errorf("error al reservar marco para el proceso PID %d: %s", pid, err)
		}
		Logger.Debug(fmt.Sprintf("Marco %d reservado para PID %d", marco, pid))
		marcos = append(marcos, marco)

		// 🔧 ¡REGISTRAR EL MARCO!
		proceso.MarcosAsignados[marco] = true
	}
	globals.MutexTablasDeMemoria.Unlock()

	Logger.Debug(fmt.Sprintf("Se reservaron %v marcos para el proceso PID %d", marcos, pid))

	Logger.Debug(fmt.Sprintf("Los datos obtenidos fueron: %s", string(datosProceso)))

	if err := RecorrerYEscribirMarcosOrdenados(pid, marcos, datosProceso, mapaSwap.Orden); err != nil {
		return 0, err
	}

	for _, marco := range marcos {
		contenidoGuardado, err := ObtenerContenidoMarco(marco)
		if err != nil {
			return 0, fmt.Errorf("error al obtener contenido del marco %d: %s", marco, err)
		}
		Logger.Debug(fmt.Sprintf("Marco %d con contenido %v", marco, contenidoGuardado))
	}

	Logger.Debug("Se escribió en memoria el archivo SWAP")
	LimpiarRangoEnArchivo(file, mapaSwap.Base, mapaSwap.Limite)
	LiberarMemoriaSwap(pid)

	Logger.Debug(fmt.Sprintf("Proceso PID %d cargado desde SWAP (fue eliminado del archivo)", pid))
	return len(marcos), nil
}

func LeerProcesoDesdeSWAP(file *os.File, base int, limite int) ([]byte, error) {
	tamano := limite - base
	buffer := make([]byte, tamano)

	n, err := io.ReadFull(file, buffer)
	if err != nil {
		return nil, fmt.Errorf("error al leer %d bytes desde SWAP: %w", tamano, err)
	}
	if n != tamano {
		return nil, fmt.Errorf("se esperaban %d bytes pero se leyeron %d", tamano, n)
	}

	return buffer, nil
}

func RecorrerYEscribirMarcosOrdenados(pid int, marcos []int, contenido []byte, ordenMarcos []globals.OrdenDeSwap) error {
	tamPagina := globals.ClientConfig.PageSize

	if len(marcos) != len(ordenMarcos) {
		return fmt.Errorf("cantidad de marcos (%d) no coincide con cantidad de entradas (%d)", len(marcos), len(ordenMarcos))
	}

	totalBytes := len(marcos) * tamPagina
	if len(contenido) < totalBytes {
		return fmt.Errorf("contenido insuficiente: se esperaban al menos %d bytes, pero hay %d", totalBytes, len(contenido))
	}

	// Asigno rutas solo si hay Indices (dentro del lock)
	globals.MutexTablasDeMemoria.Lock()
	tabla := globals.TablasDeMemoria[pid].TablaRaiz
	for i, ordenMarco := range ordenMarcos {
		if ordenMarco.Indices == nil {
			continue // sin ruta, se omite
		}
		entrada, err := BuscarEntradaPorRuta(tabla, ordenMarco.Indices)
		if err != nil {
			globals.MutexTablasDeMemoria.Unlock()
			return fmt.Errorf("no se pudo encontrar la entrada para la ruta %v: %w", ordenMarco.Indices, err)
		}
		entrada.Marco = marcos[i]
		entrada.Presente = true
		Logger.Debug(fmt.Sprintf("Asignado marco %d en ruta %v", marcos[i], ordenMarco.Indices))
	}
	globals.MutexTablasDeMemoria.Unlock()

	// Escribir el contenido completo de todos los marcos (siempre)
	offset := 0
	for i, _ := range ordenMarcos {
		marco := marcos[i]
		Logger.Debug(fmt.Sprintf("Escribiendo marco %d para PID %d (offset %d)", marco, pid, offset))
		EscribirMarcoCompleto(marco, pid, contenido[offset:offset+tamPagina])
		Logger.Debug(fmt.Sprintf("En el PID <%d> se escribió: %s", pid, string(contenido[offset:offset+tamPagina])))
		offset += tamPagina
	}

	return nil
}

// Función auxiliar que, dado el árbol de tablas, sigue la ruta de índices para obtener la entrada deseada
func BuscarEntradaPorRuta(tabla globals.TablaNivel, ruta []int) (*globals.EntradaTabla, error) {
	if len(ruta) == 0 {
		return nil, fmt.Errorf("ruta vacía")
	}

	actual := tabla
	var entrada *globals.EntradaTabla
	for i, indice := range ruta {
		entrada = actual[indice]
		if entrada == nil {
			return nil, fmt.Errorf("entrada nil en índice %d", indice)
		}
		if i == len(ruta)-1 {
			// Último nivel, devolvemos esta entrada
			return entrada, nil
		}
		if entrada.Subtabla == nil {
			return nil, fmt.Errorf("subtabla nil en índice %d pero la ruta continua", indice)
		}
		actual = *entrada.Subtabla
	}

	return nil, fmt.Errorf("ruta inválida")
}

func LiberarMemoriaSwap(pid int) error {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()
	proc, ok := globals.ProcesosEnSwap[pid]
	if !ok {
		return fmt.Errorf("proceso PID %d no encontrado en SWAP", pid)
	}

	Logger.Debug(fmt.Sprintf("liberando region SWAP: PID %d, base %d, limite %d", proc.Pid, proc.Base, proc.Limite))
	delete(globals.ProcesosEnSwap, pid)

	Logger.Debug(fmt.Sprintf("memoria SWAP liberada para el proceso PID %d", pid))
	return nil
}

func LimpiarRangoEnArchivo(file *os.File, base int64, limite int64) error {
	pageSize := int64(globals.ClientConfig.PageSize)
	cantLineas := (limite - base) / pageSize

	// Validación extra por si no es múltiplo exacto
	if (limite-base)%pageSize != 0 {
		return fmt.Errorf("el rango no es múltiplo del tamaño de página")
	}

	// Generar una "página vacía" con espacios
	lineaVacia := []byte(strings.Repeat(" ", int(pageSize)))

	for i := int64(0); i < cantLineas; i++ {
		offset := base + i*pageSize
		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return fmt.Errorf("error al posicionarse en archivo: %s", err)
		}
		if _, err := file.Write(lineaVacia); err != nil {
			return fmt.Errorf("error al escribir marco vacío: %s", err)
		}
	}
	return nil
}

// ========== Memory DUMP ============================
func MemoryDump(w http.ResponseWriter, r *http.Request) {
	var pid int

	//Decodificar JSON
	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de memory dump: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	_, ok := globals.TablasDeMemoria[pid]
	if !ok {
		http.Error(w, fmt.Sprintf("no se encontro el proceso con PID %d", pid), http.StatusNotFound)
		return
	}
	Logger.Info(fmt.Sprintf("## PID: <%d> - Memory Dump solicitado", pid))

	err := GenerarArchivoMemoryDump(pid)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al generar memory dump para PID %d: %s", pid, err))
		http.Error(w, fmt.Sprintf("error al generar memory dump: %s", err), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func GenerarArchivoMemoryDump(pid int) error {
	dirPath := globals.ClientConfig.DumpPath

	//Crear directorio si no existe
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return fmt.Errorf("error al crear directorio de dump: %s", err)
	}

	timestamp := time.Now().Format("2006-01-02_15-04-05") // formato AAAA-MM-DD_HH-MM-SS
	fileName := fmt.Sprintf("%d-%s.dmp", pid, timestamp)
	fullPath := filepath.Join(dirPath, fileName)

	//abrir o crear archivo dump
	file, err := os.OpenFile(fullPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo de dump: %s", err)
	}
	defer file.Close()

	marcos, err := ObtenerTodosLosMarcosAsignados(pid)
	if err != nil {
		return fmt.Errorf("error al obtener marcos del proceso PID %d: %s", pid, err)
	}

	for i, marco := range marcos {
		contenido, err := ObtenerContenidoMarco(marco)
		if err != nil {
			Logger.Error("Fallo al obtener marco", "marco", marco, "indice", i, "error", err)
			return fmt.Errorf("error al obtener marco %d (indice %d): %w", marco, i, err)
		}

		if len(contenido) == 0 {
			Logger.Debug(fmt.Sprintf("Marco %d (indice %d) está vacío, se omite en dump", marco, i))
			continue
		}

		if _, err := file.Write(contenido); err != nil {
			Logger.Error("Fallo al escribir marco en dump", "marco", marco, "indice", i, "error", err)
			return fmt.Errorf("error al escribir marco %d (indice %d) en dump: %w", marco, i, err)
		}
	}

	time.Sleep(time.Duration(globals.ClientConfig.MemoryDelay) * time.Millisecond)

	Logger.Debug(fmt.Sprintf("dump generado correctamente para el proceso PID %d", pid))
	return nil
}

func ContenidoValido(data []byte) []byte {
	for i, b := range data {
		if b == 0 {
			return data[:i]
		}
	}
	return data
}

func LimpiarArchivoSwap() {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	path := globals.ClientConfig.SwapfilePath

	// Verificar si el archivo existe
	if _, err := os.Stat(path); os.IsNotExist(err) {
		Logger.Debug("Archivo SWAP no existe, no se limpia")
		return
	}

	// Truncar el archivo existente
	file, err := os.OpenFile(path, os.O_RDWR|os.O_TRUNC, 0666)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al truncar archivo SWAP: %s", err))
		return
	}
	defer file.Close()

	Logger.Debug("Archivo SWAP truncado correctamente")
}

// ========== INICIO DE ERRORES / CONFIGS / LOGS ===================================
func IniciarServidor(config string) {
	globals.ClientConfig = &globals.Config{}
	err := IniciarConfiguracion(config)

	if err != nil {
		log.Fatalf("No se pudo cargar la configuracion: %s", err.Error())
	}

	ConfigurarLogger(globals.ClientConfig.LogLevel)

	LimpiarArchivoSwap()

	// Inicializar estructuras dependientes de la config
	InicializarEstructurasMemoria()

	log.Println("Memoria iniciada")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortMemory), nil)

	if err != nil {
		Logger.Error("Error al conectarse con el servidor")
	}
}

func IniciarConfiguracion(config string) error {
	path := fmt.Sprintf("config/config-%s.json", config)
	configFile, err := os.Open(path)
	if err != nil {
		return err
	}
	defer configFile.Close()

	jsonParser := json.NewDecoder(configFile)
	if err := jsonParser.Decode(globals.ClientConfig); err != nil {
		return err
	}
	return nil
}

// Logger global
var Logger *slog.Logger

// Inicializa el logger global con consola + archivo
func ConfigurarLogger(nivel string) {
	logLevel := parsearNivel(nivel)

	// Crear carpeta de logs
	_ = os.MkdirAll("logs", os.ModePerm)

	// Abrir archivo de log
	archivo, err := os.OpenFile("logs/memoria.log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0666)
	if err != nil {
		log.Fatalf("No se pudo abrir archivo de log: %v", err)
	}

	// Handler para archivo
	handlerArchivo := slog.NewTextHandler(archivo, &slog.HandlerOptions{
		Level: logLevel,
	})

	// Handler para consola con colores (usando ColorHandler que envuelve otro handler real)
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
	Logger.Debug("Logger iniciado correctamente")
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
