package main

import (
	"log"
	"net/http"
	"strconv"

	"github.com/sisoputnfrba/tp-golang/memoria/globals"
	"github.com/sisoputnfrba/tp-golang/memoria/utils"
	"github.com/sisoputnfrba/tp-golang/utils/connectionUtils"
)

func main() {
	utils.ConfigurarLogger()
	utils.IniciarServidor()

	http.HandleFunc("POST /handshake", utils.LeerArchivoDePseudocodigo) 



}
