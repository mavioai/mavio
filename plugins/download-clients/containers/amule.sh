# Sets aMule's eD2k ports to the peer port before it starts, TCP and UDP
# alike, which the server publishes: in the image's script writing its
# configuration on the first start, and in its configuration's [eMule]
# section after that.
set -e
port="$MAVIO_PEER_PORT"
sed -i "s/^Port=4662\$/Port=$port/; s/^UDPPort=4672\$/UDPPort=$port/" /home/amule/amule-config.sh
conf=/home/amule/.aMule/amule.conf
if [ -f "$conf" ]; then
    awk -v port="$port" '/^\[/ { section = $0 } section == "[eMule]" && /^(UDP)?Port=/ { sub(/=.*/, "=" port) } { print }' "$conf" > "$conf.mavio"
    cat "$conf.mavio" > "$conf"
    rm "$conf.mavio"
fi
