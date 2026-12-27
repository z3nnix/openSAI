#!/bin/sh

FILE="vocabulary.bot"

if [ ! -f "$FILE" ]; then
  echo "The file vocabulary.bot does not exist."
  exit 1
fi

TEMP_FILE=$(mktemp)

if [ -n "$1" ]; then
  SYMBOL="$1"
  
  printf "Are you sure you want to delete lines containing the symbol(s) '$SYMBOL', https://, http://, and @? (Y/n) "
  read REPLY
  
  if [ "$REPLY" != "y" ] && [ "$REPLY" != "Y" ]; then
    echo "Operation canceled."
    exit 0
  fi

  grep -vE "$SYMBOL|https://|http://|@" "$FILE" | sort | uniq > "$TEMP_FILE"
else
  grep -vE "https://|http://|@" "$FILE" | sort | uniq > "$TEMP_FILE"
fi

mv "$TEMP_FILE" "$FILE"

echo "Done."

exit 0
