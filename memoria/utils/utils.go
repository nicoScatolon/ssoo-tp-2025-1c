package utils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"log/slog"
	"time"
	"path/filepath"


	"github.com/sisoputnfrba/tp-golang/memoria/globals"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

// --- Inicializacin del Proceso ---
func InicializarProceso(w http.ResponseWriter, r *http.Request) {
	var info globals.InfoProceso

	if err := json.NewDecoder(r.Body).Decode(&info); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de inicializacion: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	ok := InicializarProcesoEnMemoria(info)
	if !ok {
		http.Error(w, "NO_OK", http.StatusConflict) // 409 indica "conflicto de recursos"
		return
	}

	Logger.Info(fmt.Sprintf("## PID: %d - Proceso Creado - Tamanio: %d", info.Pcb.Pid, info.Tamanio))
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// InicializarProcesoEnMemoria realiza toda la logica de reserva de marcos, subtablas, etc.
func InicializarProcesoEnMemoria(info globals.InfoProceso) bool {
	// Validacion: asegurar estructuras inicializadas
	if globals.MemoriaFisica == nil || globals.TotalFrames == 0 || len(globals.BitmapMarcos) == 0 {
		Logger.Error(fmt.Sprintf("[PID %d] estructuras de memoria no inicializadas", info.Pcb.Pid))
		return false
	}
	pid := info.Pcb.Pid
	tamanio := info.Tamanio

	paginasNecesarias, err := CalcularMarcosNecesarios(tamanio, globals.ClientConfig.PageSize)
	if err != nil {
		Logger.Error(fmt.Sprintf("error al calcular paginas: %s", err))
		return false
	}
	marcosLibres := ContarMarcosLibres()

	if marcosLibres < paginasNecesarias {
		Logger.Warn(fmt.Sprintf("[PID %d] no hay marcos suficientes: necesita %d, hay %d", pid, paginasNecesarias, marcosLibres))
		return false
	}

	tablaRaiz := make(globals.TablaNivel)
	marcosReservados := make([]int, 0, paginasNecesarias)

	for pagina := 0; pagina < paginasNecesarias; pagina++ {
		marco, err := ReservarYDevolverMarcoLibre()
		if err!=nil {
			Logger.Error(fmt.Sprintf("[PID %d] no se pudo reservar marco para pagina {%d}, %s", pid, pagina,err))
			LiberarMarcos(marcosReservados)
			return false
		}

		if pagina >= len(info.IndicesPorPagina) {
			Logger.Error(fmt.Sprintf("[PID %d] no hay indices suficientes para pagina %d", pid, pagina))
			LiberarMarcos(marcosReservados)
			return false
		}
		indices := info.IndicesPorPagina[pagina]

		err = AsignarPagina(tablaRaiz, indices, marco)
		if err != nil {
			Logger.Error(fmt.Sprintf("[PID %d] Error al asignar pagina %d: %s", pid, pagina, err))
			LiberarMarcos(marcosReservados)
			return false
		}
		marcosReservados = append(marcosReservados, marco)
		Logger.Debug(fmt.Sprintf("[PID %d] asignada pagina %d al marco %d", pid, pagina, marco))
	}

	globals.MutexTablasDeMemoria.Lock()
	globals.TablasDeMemoria[pid] = &globals.TablaPorProceso{
		TablaRaiz:      tablaRaiz,
		PaginasTotales: paginasNecesarias,
	}
	globals.MutexTablasDeMemoria.Unlock()

	

	return true
}

// Dividir la memoria en marcos

// devuelve una porcion de memoria correspondiente al marco dado
func ObtenerMarco(n int) ([]byte, error) {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	if n < 0 || n >= globals.TotalFrames {
		return nil, fmt.Errorf("marco fuera de rango: %d", n)
	}

	inicio := n * globals.ClientConfig.PageSize
	fin := inicio + globals.ClientConfig.PageSize

	Logger.Info(fmt.Sprintf("## PID: <PID> - Lectura - Dir. Fisica: %d - Tamanio: %d", n*globals.ClientConfig.PageSize, globals.ClientConfig.PageSize))

	return globals.MemoriaFisica[inicio:fin], nil
}

func EscribirMarcoCompleto (marco int,pid int, contenido []byte) error{
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()

	if len(contenido) != globals.ClientConfig.PageSize{
		err := fmt.Errorf("contenido distinto de tamanio de pagina")
		return err
	}
	if marco < 0 || marco >= globals.TotalFrames {
		return fmt.Errorf("marco fuera de rango: %d", marco)
	}

	inicio := marco * globals.ClientConfig.PageSize
	fin := inicio + globals.ClientConfig.PageSize
	
	copy(globals.MemoriaFisica[inicio:fin], contenido)

	Logger.Info(fmt.Sprintf("## PID: %d - Escritura - Dir. Fisica: %d - Tamanio: %d", pid, marco*globals.ClientConfig.PageSize, globals.ClientConfig.PageSize))
	return nil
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

func LiberarMarco(n int) error {
	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()
	if n < 0 || n >= globals.TotalFrames {
		return fmt.Errorf("marco fuera de rango: %d", n)
	}
	if !globals.BitmapMarcos[n] {
		return fmt.Errorf("el marco %d ya estaba libre", n)
	}
	globals.BitmapMarcos[n] = false
	return nil
}

func LiberarMarcos(marcos []int) bool {
	for _, m := range marcos {
		err := LiberarMarco(m)
		if err != nil {
			Logger.Error(fmt.Sprintf("error al liberar marco %d: %s", m, err))
		}
	}
	return true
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

// AsignarPagina recorre (o crea) las subtablas necesarias para una pagina logica
// y asigna el marco fisico al ultimo nivel.
//
// tabla: tabla raiz del proceso
// indices: slice de indices jerarquicos (uno por nivel) (ENTRADAS DE TABLAS)
// marco: numero de marco a asignar
//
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

func ObtenerMarcoFisico(w http.ResponseWriter, r *http.Request) {
	var peticion struct {
		Pid     int   `json:"pid"`
		Indices []int `json:"indices"`
	}

	if err := json.NewDecoder(r.Body).Decode(&peticion); err != nil {
		http.Error(w, "error de formato", http.StatusBadRequest)
		return
	}

	marco, err := ObtenerMarcoDesdeIndices(peticion.Pid, peticion.Indices)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	resp := map[string]int{"marco": marco}
	json.NewEncoder(w).Encode(resp)

	Logger.Debug(fmt.Sprintf("PID %d - marco obtenido desde indices %v: %d", peticion.Pid, peticion.Indices, marco))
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

func ObtenerMarcosDeProceso(pid int) ([]int, error) {
	globals.MutexTablasDeMemoria.Lock()
	proceso, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.Unlock()

	if !ok {
		return nil, fmt.Errorf("proceso con PID %d no encontrado", pid)
	}

	marcos := RecorrerTablaParaObtenerMarcos(proceso.TablaRaiz)

	if len(marcos) == 0 {
		return nil, fmt.Errorf("no se encontraron marcos para el proceso con PID %d", pid)
	}

	return marcos, nil
}

// devuelve todos los marcos de un proceso   recorrindo la tabla de paginas
func RecorrerTablaParaObtenerMarcos(tabla globals.TablaNivel) []int {
	marcos := []int{}

	for _, entrada := range tabla {
		if entrada.Presente {
			marcos = append(marcos, entrada.Marco)
		}
		if entrada.Subtabla != nil {
			pagina := RecorrerTablaParaObtenerMarcos(*entrada.Subtabla)
			marcos = append(marcos, pagina...)
		}
	}

	return marcos
}

func CalcularMarcosNecesarios(tamanio int, pageSize int) (int, error) {
	if tamanio <= 0 {
		return 0, fmt.Errorf("el tamanio del proceso no puede ser menor o igual a 0: %d", tamanio)
	}
	if pageSize <= 0 {
		return 0, fmt.Errorf("el tamanio de pagina debe ser mayor a 0: %d", pageSize)
	}

	if tamanio%pageSize == 0 {
		return tamanio / pageSize, nil
	}
	return tamanio/pageSize + 1, nil
}

// --- Suspension del Proceso ---
func SuspenderProceso(w http.ResponseWriter, r *http.Request) {
	var pid int

	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de suspension: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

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
	if err := LiberarMemoriaFisica(pid); err != nil {
		Logger.Error(fmt.Sprintf("error al liberar memoria del proceso PID %d: %s", pid, err))
		http.Error(w, "error al liberar memoria", http.StatusInternalServerError)
		return
	}

	Logger.Info(fmt.Sprintf("Proceso PID %d suspendido correctamente", pid))
	w.WriteHeader(http.StatusOK)
}

func LiberarMemoriaFisica(pid int) error {
	marcos, err := ObtenerMarcosDeProceso(pid)

	if err != nil {
		return fmt.Errorf("error al obtener marcos del proceso PID %d: %s", pid, err)
	}

	ok := LiberarMarcos(marcos)
	if !ok {
		return fmt.Errorf("error al liberar uno o mas marcos del proceso PID %d", pid)
	}

	paginasTotales := globals.TablasDeMemoria[pid].PaginasTotales
	if len(marcos) != paginasTotales {
		return fmt.Errorf("no se liberaron todos los marcos del proceso PID %d, se liberaron %d de %d", pid, len(marcos), paginasTotales)
	}

	Logger.Debug(fmt.Sprintf("memoria liberada para el proceso PID %d", pid))

	return nil
}

// --- Des-Suspension del Proceso ---
func DesSuspenderProceso(w http.ResponseWriter, r *http.Request) {
	var pid int

	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de des-suspension: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Verificar si el proceso ya esta en memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if ok {
		Logger.Warn(fmt.Sprintf("proceso PID %d ya esta en memoria, no se puede des-suspender", pid))
		http.Error(w, "proceso ya en memoria", http.StatusConflict)
		return
	}

	// Cargar el proceso desde SWAP
	if err := CargarProcesoDesdeSwap(pid); err != nil {
		Logger.Error(fmt.Sprintf("error al cargar el proceso PID %d desde SWAP", pid))
		http.Error(w, "error al cargar desde SWAP", http.StatusInternalServerError)
		return
	}

	Logger.Info(fmt.Sprintf("Proceso PID %d des-suspendido correctamente", pid))
	w.WriteHeader(http.StatusOK)
}

// --- Finalizacion del Proceso ---
func FinalizarProceso(w http.ResponseWriter, r *http.Request) {
	var pid int

	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de finalizacion: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Verificar si el proceso existe en la memoria
	globals.MutexTablasDeMemoria.RLock()
	_, ok := globals.TablasDeMemoria[pid]
	globals.MutexTablasDeMemoria.RUnlock()
	if !ok {
		Logger.Error(fmt.Sprintf("proceso PID %d no encontrado para finalizacion", pid))
		http.Error(w, "proceso no encontrado", http.StatusNotFound)
		return
	}

	// Liberar la memoria del proceso
	if err := LiberarMemoriaFisica(pid); err != nil {
		Logger.Error(fmt.Sprintf("error al liberar memoria del proceso PID %d: %s", pid, err))
		http.Error(w, "error al liberar memoria", http.StatusInternalServerError)
		return
	}


	if err := EliminarProcesoDeSwap(pid) ; err != nil {
		Logger.Error(fmt.Sprintf("error al liberar memoria en SWAP del proceso PID %d: %s", pid, err))
		http.Error(w, "error al liberar memoria en SWAP", http.StatusInternalServerError)
		return
	}

	// Eliminar el proceso de la tabla de memoria
	globals.MutexTablasDeMemoria.Lock()
	delete(globals.TablasDeMemoria, pid)
	globals.MutexTablasDeMemoria.Unlock()

	met:=globals.MetricasPorProceso[pid]
	Logger.Info(fmt.Sprintf(
    "## PID: %d - Proceso Destruido - Metricas - Acc.T.Pag: %d; Inst.Sol.: %d; Baj.SWAP: %d; Sub.Mem.Prin.: %d; Lec.Mem.: %d; Esc.Mem.: %d",
		pid,
    	met.AccesosTP,
    	met.Instrucciones,
    	met.BajadasSwap,
    	met.SubidasMemoria,
    	met.Lecturas,
    	met.Escrituras,
		))

	w.WriteHeader(http.StatusOK)
}

func EliminarProcesoDeSwap (pid int) error{
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	path := globals.ClientConfig.SwapfilePath

	file, err := os.OpenFile(path, os.O_RDWR, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()

	mapaSwap, err := CargarMapaDeSwap(pid)
	if err != nil {
		return fmt.Errorf("error al cargar mapa de SWAP para PID %d: %s", pid, err)
	}

	if _, err := file.Seek(int64(mapaSwap.Base), io.SeekStart); err != nil {
		return fmt.Errorf("error al posicionarse en SWAP: %s", err)
	}

	if err := LimpiarRangoEnArchivo(file, mapaSwap.Base, mapaSwap.Limite); err != nil {
		return  err
	}

	if err := LiberarMemoriaSwap(pid); err != nil {
		return  err
	}
	return nil
}


//===========Memoria Sistema=========================

// Leer archivo de pseudocodigo, se recibe un Handshake desde kernell
func LeerInstruccionesProceso(w http.ResponseWriter, r *http.Request) {
	var infoProceso globals.InfoInstruccionesProceso

	if err := json.NewDecoder(r.Body).Decode(&infoProceso); err != nil {
		Logger.Error(fmt.Sprintf("Error al decodificar handshake: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	// Abrir el archivo recibido
	file, err := os.Open(infoProceso.Path)

	if err != nil {
		Logger.Error("error al abrir archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "no se pudo abrir el archivo", http.StatusInternalServerError)
		return
	}

	defer file.Close()

	// Leer linea por linea
	var instrucciones []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		instrucciones = append(instrucciones, scanner.Text())
	}

	if err := scanner.Err(); err != nil {
		Logger.Error("Error al leer archivo %s: %v", infoProceso.Path, err)
		http.Error(w, "error al leer el archivo", http.StatusInternalServerError)
		return
	}

	// Guardar instrucciones en la matriz global
	globals.MutexInstruccionesPorProceso.Lock()
	globals.InstruccionesPorProceso[infoProceso.Pcb.Pid] = instrucciones
	globals.MutexInstruccionesPorProceso.Unlock()

	//log de proceso creado
	Logger.Info(fmt.Sprintf("Archivo cargado: PID %d, %d instrucciones", infoProceso.Pcb.Pid, len(instrucciones)))

	w.WriteHeader(http.StatusOK)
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

	Logger.Info(fmt.Sprintf("## PID: %d - Obtener instruccion: %d - Instruccion: %s", peticion.Pid, peticion.NroInstruccion, instruccion))
}

// memoria del usuario
func ObtenerEspacioLibre(w http.ResponseWriter, r *http.Request) {
	//calculamos los marcos libres
	marcosLibres := ContarMarcosLibres()
	tamanioMarco := globals.ClientConfig.PageSize

	//Calculamos el espacio libre en bytes
	espacioLibre := marcosLibres * tamanioMarco

	resp := map[string]int{"espacioLibre": espacioLibre}
	json.NewEncoder(w).Encode(resp)

	Logger.Debug(fmt.Sprintf("Espacio libre consultado: %d bytes (%d marcos)", espacioLibre, marcosLibres))
}

//========== Memoria SWAP ============================

// Guardar un proceso suspendido en SWAP
func GuardarProcesoEnSwap(pid int) error {
	path := globals.ClientConfig.SwapfilePath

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

	if err := EscribirMarcosSecuencialmente(file, pid); err != nil {
		return fmt.Errorf("error al escribir paginas en SWAP: %s", err)
	}

	// Posicion final (limite)
	limite, err := file.Seek(0, io.SeekCurrent)
	if err != nil {
		return fmt.Errorf("error al obtener la posicion final del archivo SWAP: %s", err)
	}

	// Guardar en el mapa de procesos en SWAP
	GuardarEnMapaDeSwap(pid, base, limite)

	Logger.Debug(fmt.Sprintf("proceso PID %d guardado correctamente en SWAP", pid))
	return nil
}

func ProcesoYaExisteEnSwap(pid int) bool {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()
	_, existe := globals.ProcesosEnSwap[pid]
	return existe
}

func EscribirMarcosSecuencialmente(file *os.File, pid int) error {
	marcos, err := ObtenerMarcosDeProceso(pid)
	if err != nil {
		return fmt.Errorf("error al obtener marcos del proceso PID %d: %s", pid, err)
	}

	for i, marco := range marcos {
		contenidoMarco, err := ObtenerMarco(marco)
		if err != nil {
			return fmt.Errorf("error al obtener contenido del marco %d (indice %d): %w", marco, i, err)
		}

		if _, err := file.Write(contenidoMarco); err != nil {
			return fmt.Errorf("error al escribir marco %d (indice %d) en SWAP: %w", marco, i, err)
		}
	}
	return nil
}

func GuardarEnMapaDeSwap(pid int, base int64, limite int64) {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	globals.ProcesosEnSwap[pid] = &globals.InfoProcesoSWAP{
		Pid:    pid,
		Base:   base,
		Limite: limite,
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
func CargarProcesoDesdeSwap(pid int) error {
	globals.MutexArchivoSwap.Lock()
	defer globals.MutexArchivoSwap.Unlock()

	path := globals.ClientConfig.SwapfilePath

	file, err := os.OpenFile(path, os.O_RDWR, 0666)
	if err != nil {
		return fmt.Errorf("error al abrir archivo SWAP: %s", err)
	}
	defer file.Close()

	mapaSwap, err := CargarMapaDeSwap(pid)
	if err != nil {
		return fmt.Errorf("error al cargar mapa de SWAP para PID %d: %s", pid, err)
	}

	if _, err := file.Seek(int64(mapaSwap.Base), io.SeekStart); err != nil {
		return fmt.Errorf("error al posicionarse en SWAP: %s", err)
	}

	datosProceso, err := LeerProcesoDesdeSWAP(file, mapaSwap.Limite - mapaSwap.Base)
	if err != nil {
		return err
	}

	if err := RecorrerYEscribirMarcos(pid, datosProceso); err != nil {
		return err
	}
	LimpiarRangoEnArchivo(file, mapaSwap.Base, mapaSwap.Limite)
	LiberarMemoriaSwap(pid)

	Logger.Debug(fmt.Sprintf("Proceso PID %d cargado desde SWAP (fue eliminado del archivo)", pid))
	return nil
}

func LeerProcesoDesdeSWAP(file *os.File, size int64) ([]byte, error) {

	pathBytes := make([]byte, size)
	if _, err := io.ReadFull(file, pathBytes); err != nil {
		return nil, fmt.Errorf("error al leer path del proceso: %s", err)
	}

	return pathBytes, nil
}

func RecorrerYEscribirMarcos(pid int, contenido []byte) error{
	globals.MutexTablasDeMemoria.Lock()
	defer globals.MutexTablasDeMemoria.Unlock()

	tamPagina := globals.ClientConfig.PageSize
	tabla := globals.TablasDeMemoria[pid].TablaRaiz

	for _, entrada := range tabla {
		if entrada.Presente {
			marco, err := ReservarYDevolverMarcoLibre()
			if err != nil {
				return err
			}
			entrada.Marco = marco

			EscribirMarcoCompleto(pid,marco, contenido[:tamPagina])
			contenido = contenido[tamPagina:]

		}
		if entrada.Subtabla != nil {
			RecorrerTablaParaObtenerMarcos(*entrada.Subtabla)
		}
	}

	return nil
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
	longitud := limite - base
	// Crear un slice lleno de ceros
	espacioVacio := make([]byte, longitud)

	// Posicionarse en el offset base
	if _, err := file.Seek(base, io.SeekStart); err != nil {
		return fmt.Errorf("error al posicionarse en archivo: %s", err)
	}

	// Escribir los ceros
	if _, err := file.Write(espacioVacio); err != nil {
		return fmt.Errorf("error al sobrescribir el archivo: %s", err)
	}

	return nil
}

//========== Memory DUMP ============================
func MemoryDump(w http.ResponseWriter, r *http.Request){
	var pid int

	//Decodificar JSON
	if err := json.NewDecoder(r.Body).Decode(&pid); err != nil {
		Logger.Error(fmt.Sprintf("error al decodificar JSON de memory dump: %s", err))
		http.Error(w, "error al decodificar JSON", http.StatusBadRequest)
		return
	}

	globals.MutexMemoriaFisica.Lock()
	defer globals.MutexMemoriaFisica.Unlock()
	_, ok := globals.TablasDeMemoria[pid]
	if !ok{
		http.Error(w, fmt.Sprintf("no se encontro el proceso con PID %d", pid), http.StatusNotFound)
		return
	}
	Logger.Info(fmt.Sprintf("## PID: %d - Memory Dump solicitado", pid))
	GenerarArchivoMemoryDump(pid)
}

func GenerarArchivoMemoryDump(pid int) error{
	filepath:= globals.ClientConfig.DumpPath


	timestamp := time.Now().Format("2006-01-02_15-04-05") // formato legible y seguro para nombres de archivo
	fileName := fmt.Sprintf("%d-%s.dmp", pid, timestamp)
	fullPath := filepath.Join(globals.ClientConfig.DumpPath, fileName)


	//abrir o crear archivo dump
	file, err := os.OpenFile(fullPath,os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0666)
	if err!=nil{
		return fmt.Errorf("error al abrir archivo de dump: %s",err)
	}
	defer file.Close()

	marcos, err :=ObtenerMarcosDeProceso(pid)
	if err != nil{
		return fmt.Errorf("error al obtener marcos del proceso PIDF %d: %s", pid,err)
	}
	
	for i, marco := range marcos {
		contenido, err := ObtenerMarco(marco)
		if err != nil {
			return fmt.Errorf("error al obtener marco %d (indice %d): %w", marco, i, err)
		}

		if _, err := file.Write(contenido); err != nil {
			return fmt.Errorf("error al escribir marco %d (indice %d) en dump: %w", marco, i, err)
		}
	}

	Logger.Debug(fmt.Sprintf("dump generado correctamente para el proceso PID %d", pid))
	return nil
}


//========== Otros ===================================

var Logger *slog.Logger

func ConfigurarLogger() {
	nombreArchivo := "logs/memoria.log"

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
	switch globals.ClientConfig.LogLevel {
	case "DEBUG":
		logLevel = slog.LevelDebug
	case "INFO":
		logLevel = slog.LevelInfo
	case "WARN":
		logLevel = slog.LevelWarn
	case "ERROR":
		logLevel = slog.LevelError
	default:
		logLevel = slog.LevelInfo
	}

	handler := slog.NewTextHandler(io.MultiWriter(os.Stdout, logFile), &slog.HandlerOptions{
		Level:     logLevel,
		AddSource: false,
	})

	Logger = slog.New(handler)
	Logger.Info("Logger de memoria iniciado correctamente")
}


func InicializarEstructurasMemoria() {
	globals.MemoriaFisica = make([]byte, globals.ClientConfig.MemorySize)
	globals.TotalFrames = globals.ClientConfig.MemorySize / globals.ClientConfig.PageSize
	globals.BitmapMarcos = make([]bool, globals.TotalFrames)
}

func IniciarServidor() {
	globals.ClientConfig = &globals.Config{}
	err := connectionUtils.IniciarConfiguracion("config/configMemoria.json", globals.ClientConfig)

	if err != nil {
		Logger.Error(fmt.Sprintf("No se pudo cargar la configuracion: %s", err.Error()))
	}

	// Inicializar estructuras dependientes de la config
	InicializarEstructurasMemoria()

	mux := http.NewServeMux()
	mux.HandleFunc("/mensaje", connectionUtils.RecibirMensaje)
	mux.HandleFunc("/obtener-marco", ObtenerMarcoFisico)
	Logger.Debug("Memoria iniciado ")
	err = http.ListenAndServe(":"+strconv.Itoa(globals.ClientConfig.PortMemory), mux)

	if err != nil {
		Logger.Error("Error al conectarse con el servidor")
	}
}

